#!/usr/bin/env python3
"""arcmedia.heibaidao.cn（CDN 参考素材域名）证书轮换脚本。

背景
----
ArcReel 的参考素材走 CDN 域名 ``arcmedia.heibaidao.cn``（腾讯云 CDN，回源 COS）。
该域名用的是 TrustAsia C1 DV Free 免费证书，**有效期只有 3 个月**，到期后
上游（H3/SeetaCloud 网关、new-api）拉参考图会直接报
``x509: certificate has expired``，整单 400 ``invalid_reference_image``。

跨账号的坑
----------
arcmedia 相关的东西分属**两个腾讯云账号**：

- **DNS 账号 100046072329**：托管 ``heibaidao.cn`` 的 DNS 解析（DNSPod），
  同时是 SSL 证书服务账号。免费 DV 证书要用 ``DNS_AUTO`` 自动验证，
  **前提是域名解析与证书归属同一账号** —— 所以证书必须在**这个账号**申请。
- **CDN 账号 100052386731**：持有 arcmedia 这个 CDN 域名，证书要托管并
  部署到**这个账号**的 CDN 上。

两个账号的密钥互不通用（本仓库不保存明文，见下）。

流程
----
1. 在 DNS 账号申请 ``arcmedia.heibaidao.cn`` 免费 DV 证书（``DNS_AUTO``）。
   腾讯云会自动写一条 ``_dnsauth.arcmedia`` TXT 记录到 DNSPod。
2. 等 CA 签发（通常 1~5 分钟；``StatusName`` 从「待验证」变「已颁发」）。
3. 下载 nginx 格式包，取完整证书链 + 私钥，拼成 fullchain PEM。
4. 把 PEM **上传到 CDN 账号**的 SSL 证书管理（``UploadCertificate``，
   ``CertificateUse=CDN``），拿到 CDN 账号内的 CertId。
5. 用 ``UpdateDomainConfig`` 把该 CertId 部署到 arcmedia 域名的 Https 配置
   （其余开关保持原值：Http2=on、TLSv1.2/1.3、Hsts=off）。

用法
----
    export TC_DNS_SECRET_ID=...   # DNS/SSL 账号（100046072329）
    export TC_DNS_SECRET_KEY=...
    export TC_CDN_SECRET_ID=...   # CDN 账号（100052386731）
    export TC_CDN_SECRET_KEY=...
    python3 scripts/rotate-arcmedia-cert.py

    # 只看当前状态，不改动任何东西
    python3 scripts/rotate-arcmedia-cert.py --status

⚠️ **不要**把 ``ApplyCertificate`` 的 ``OldCertificateId`` 指向一张正在使用的
证书来做「试续费」：那会真的签发一张重复证书并占用免费额度（免费额度按
账号计、每张都要手动清理）。本脚本不传该参数。
"""

import argparse
import json
import os
import re
import sys
import time
import urllib.request
import zipfile
import io

DOMAIN = "arcmedia.heibaidao.cn"
POLL_INTERVAL = 20
POLL_ROUNDS = 30  # 10 分钟

SKIP_SSL_MODULES = ("criterion",)


def _require_env(*names):
    missing = [n for n in names if not os.environ.get(n)]
    if missing:
        sys.exit("缺少环境变量: %s" % ", ".join(missing))
    return [os.environ[n] for n in names]


def _ssl_client(secret_id, secret_key):
    from tencentcloud.common import credential
    from tencentcloud.ssl.v20191205 import ssl_client

    return ssl_client.SslClient(credential.Credential(secret_id, secret_key), "")


def _cdn_client(secret_id, secret_key):
    from tencentcloud.common import credential
    from tencentcloud.cdn.v20180606 import cdn_client

    return cdn_client.CdnClient(credential.Credential(secret_id, secret_key), "")


def show_status(dns_id, dns_key, cdn_id, cdn_key):
    """只读：打印两账号下 arcmedia 的证书状态与 CDN 域名 HTTPS 配置。"""
    from tencentcloud.ssl.v20191205 import models as ssl_models

    print("=== SSL 证书（DNS 账号）===")
    sc = _ssl_client(dns_id, dns_key)
    resp = sc.DescribeCertificates(ssl_models.DescribeCertificatesRequest())
    for c in resp.Certificates or []:
        if c.Domain != DOMAIN:
            continue
        print(
            "  id=%s status=%s end=%s hosting=%s"
            % (c.CertificateId, c.StatusName, c.CertEndTime, getattr(c, "HostingStatus", None))
        )

    print("=== SSL 证书（CDN 账号）===")
    sc2 = _ssl_client(cdn_id, cdn_key)
    resp2 = sc2.DescribeCertificates(ssl_models.DescribeCertificatesRequest())
    for c in resp2.Certificates or []:
        if c.Domain != DOMAIN:
            continue
        print(
            "  id=%s status=%s end=%s hosting=%s"
            % (c.CertificateId, c.StatusName, c.CertEndTime, getattr(c, "HostingStatus", None))
        )

    print("=== CDN 域名 HTTPS 配置 ===")
    from tencentcloud.cdn.v20180606 import models as cdn_models

    cc = _cdn_client(cdn_id, cdn_key)
    req = cdn_models.DescribeDomainsConfigRequest()
    req.Filters = [{"Name": "domain", "Value": [DOMAIN]}]
    req.Limit = 5
    for d in cc.DescribeDomainsConfig(req).Domains or []:
        ci = d.Https.CertInfo
        info = json.loads(ci.to_json_string()) if ci else {}
        print(
            "  sslStatus=%s certId=%s expire=%s deploy=%s tls=%s"
            % (
                d.Https.SslStatus,
                info.get("CertId"),
                info.get("ExpireTime"),
                info.get("DeployTime"),
                d.Https.TlsVersion,
            )
        )


def apply_certificate(dns_id, dns_key):
    """在 DNS 账号申请免费 DV 证书，返回 CertificateId。"""
    from tencentcloud.ssl.v20191205 import models as ssl_models

    sc = _ssl_client(dns_id, dns_key)
    req = ssl_models.ApplyCertificateRequest()
    req.DomainName = DOMAIN
    req.DvAuthMethod = "DNS_AUTO"
    req.PackageType = "83"
    req.ValidityPeriod = "3"
    req.CsrEncryptAlgo = "RSA"
    req.CsrKeyParameter = "2048"
    req.Alias = "%s-rotate" % DOMAIN
    req.ProjectId = 0
    req.DeleteDnsAutoRecord = False
    # 刻意不传 OldCertificateId：避免误把在用证书做成续费关系、签出重复证书。
    resp = sc.ApplyCertificate(req)
    print("已提交申请: CertificateId=%s" % resp.CertificateId)
    return resp.CertificateId


def wait_issued(dns_id, dns_key, cert_id):
    from tencentcloud.ssl.v20191205 import models as ssl_models

    sc = _ssl_client(dns_id, dns_key)
    for i in range(POLL_ROUNDS):
        req = ssl_models.DescribeCertificateDetailRequest()
        req.CertificateId = cert_id
        data = json.loads(sc.DescribeCertificateDetail(req).to_json_string())
        status = data.get("StatusName")
        print("  [%02d] status=%s end=%s" % (i + 1, status, data.get("CertEndTime")))
        if status == "已颁发":
            return True
        if status in ("已过期", "签发失败", "已取消"):
            return False
        time.sleep(POLL_INTERVAL)
    return False


def download_pem(dns_id, dns_key, cert_id):
    """下载 nginx 包并拼出 fullchain PEM（证书链 + 私钥）。"""
    from tencentcloud.ssl.v20191205 import models as ssl_models

    sc = _ssl_client(dns_id, dns_key)
    r = ssl_models.DescribeDownloadCertificateUrlRequest()
    r.CertificateId = cert_id
    url = sc.DescribeDownloadCertificateUrl(r).DownloadCertificateUrl
    with urllib.request.urlopen(url, timeout=60) as resp:
        data = resp.read()

    with zipfile.ZipFile(io.BytesIO(data)) as z:
        names = z.namelist()
        crt = next((n for n in names if n.endswith("_bundle.crt")), None)
        key = next((n for n in names if n.endswith(".key")), None)
        if not crt or not key:
            raise RuntimeError("下载包结构异常: %s" % names)
        chain = z.read(crt).decode("utf-8")
        private = z.read(key).decode("utf-8")

    certs = re.findall(r"-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----", chain, re.S)
    if not certs:
        raise RuntimeError("未从下载包解析出证书")
    return certs[0] + "\n" + "\n".join(certs[1:]) + "\n" + private


def upload_to_cdn(cdn_id, cdn_key, pem):
    """把 PEM 上传到 CDN 账号的 SSL 托管，返回 CDN 账号内的 CertId。"""
    from tencentcloud.ssl.v20191205 import models as ssl_models

    certs = re.findall(r"-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----", pem, re.S)
    key_m = re.search(r"-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----", pem, re.S)
    if not certs or not key_m:
        raise RuntimeError("PEM 解析失败")

    sc = _ssl_client(cdn_id, cdn_key)
    r = ssl_models.UploadCertificateRequest()
    r.CertificatePublicKey = certs[0] + "\n" + "\n".join(certs[1:])
    r.CertificatePrivateKey = key_m.group(0)
    r.CertificateType = "SVR"
    r.Alias = "%s-rotate" % DOMAIN
    r.ProjectId = 0
    r.CertificateUse = "CDN"
    r.Repeatable = True
    resp = sc.UploadCertificate(r)
    print("已上传到 CDN 账号: CertificateId=%s" % resp.CertificateId)
    return resp.CertificateId


def deploy_to_domain(cdn_id, cdn_key, new_cert_id):
    """把托管证书部署到 CDN 域名（其余 HTTPS 开关保持原值）。"""
    from tencentcloud.cdn.v20180606 import models as cdn_models

    cc = _cdn_client(cdn_id, cdn_key)
    req = cdn_models.DescribeDomainsConfigRequest()
    req.Filters = [{"Name": "domain", "Value": [DOMAIN]}]
    req.Limit = 5
    cur = cc.DescribeDomainsConfig(req).Domains[0]
    https = cur.Https

    cert = cdn_models.ServerCert()
    cert.CertId = new_cert_id
    cert.CertName = DOMAIN
    cert.Message = "rotated"

    new_https = cdn_models.Https()
    new_https.Switch = https.Switch or "on"
    new_https.Http2 = https.Http2 or "on"
    new_https.OcspStapling = https.OcspStapling or "off"
    new_https.VerifyClient = https.VerifyClient or "off"
    new_https.Spdy = https.Spdy or "off"
    new_https.TlsVersion = https.TlsVersion or ["TLSv1.2", "TLSv1.3"]
    new_https.CertInfo = cert
    if https.Hsts:
        h = cdn_models.Hsts()
        h.Switch = https.Hsts.Switch
        h.MaxAge = https.Hsts.MaxAge
        h.IncludeSubDomains = https.Hsts.IncludeSubDomains
        new_https.Hsts = h

    upd = cdn_models.UpdateDomainConfigRequest()
    upd.Domain = DOMAIN
    upd.Https = new_https
    cc.UpdateDomainConfig(upd)
    print("已提交部署到 CDN 域名")


def wait_deployed(cdn_id, cdn_key, new_cert_id):
    from tencentcloud.cdn.v20180606 import models as cdn_models

    cc = _cdn_client(cdn_id, cdn_key)
    for i in range(12):
        req = cdn_models.DescribeDomainsConfigRequest()
        req.Filters = [{"Name": "domain", "Value": [DOMAIN]}]
        req.Limit = 5
        d = cc.DescribeDomainsConfig(req).Domains[0]
        ci = d.Https.CertInfo
        info = json.loads(ci.to_json_string()) if ci else {}
        ok = info.get("CertId") == new_cert_id and d.Https.SslStatus == "deployed"
        print("  [%02d] sslStatus=%s certId=%s expire=%s" % (i + 1, d.Https.SslStatus, info.get("CertId"), info.get("ExpireTime")))
        if ok:
            return True
        time.sleep(20)
    return False


def verify_public():
    """公网验证：证书有效期 + 能连通。"""
    import ssl

    ctx = ssl.create_default_context()
    try:
        with urllib.request.urlopen("https://%s/" % DOMAIN, timeout=20, context=ctx) as r:
            print("公网探测: HTTP %s" % r.status)
    except urllib.error.HTTPError as e:
        # 私有桶返回 403/404 是正常的，关键是**不是**证书错误
        print("公网探测: HTTP %s（私有桶的正常响应，TLS 已通过）" % e.code)
    except Exception as e:
        print("公网探测失败: %r" % e)
        return False
    return True


def main():
    ap = argparse.ArgumentParser(description="轮换 arcmedia CDN 域名证书")
    ap.add_argument("--status", action="store_true", help="只查状态，不做任何改动")
    args = ap.parse_args()

    dns_id, dns_key = _require_env("TC_DNS_SECRET_ID", "TC_DNS_SECRET_KEY")
    cdn_id, cdn_key = _require_env("TC_CDN_SECRET_ID", "TC_CDN_SECRET_KEY")

    if args.status:
        show_status(dns_id, dns_key, cdn_id, cdn_key)
        return

    cert_id = apply_certificate(dns_id, dns_key)
    print("等待 CA 签发…")
    if not wait_issued(dns_id, dns_key, cert_id):
        sys.exit("证书未签发，终止（未触碰 CDN 侧配置）")

    pem = download_pem(dns_id, dns_key, cert_id)
    cdn_cert_id = upload_to_cdn(cdn_id, cdn_key, pem)
    deploy_to_domain(cdn_id, cdn_key, cdn_cert_id)
    if not wait_deployed(cdn_id, cdn_key, cdn_cert_id):
        sys.exit("CDN 部署未生效，请用 --status 复查")

    print()
    show_status(dns_id, dns_key, cdn_id, cdn_key)
    print()
    verify_public()
    print("完成。")


if __name__ == "__main__":
    main()
