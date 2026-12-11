import fs from 'fs'

/**
 * 一次性脚本：把「汇付斗拱统一收银台」直连新增的文案补进 6 个语言包。
 *
 * 沿用 add-servers-payment-i18n.mjs 的做法：**行级文本插入**而不是全量 JSON 重写，
 * 语言包里有 \uXXXX 转义写法的键也有重复键，全量重写会产生上千行无意义 diff。
 * 插完再跑 `bun run i18n:sync` 做基准同步。
 */

const additions = {
  en: {
    'Huifu Official': 'Huifu Official',
    'Huifu Official Gateway': 'Huifu Official Gateway',
    'Direct Huifu (DouGong) unified cashier for the web checkout; keep disabled until the merchant number, product ID, cashier project ID and both keys are verified.':
      'Direct Huifu (DouGong) unified cashier for the web checkout; keep disabled until the merchant number, product ID, cashier project ID and both keys are verified.',
    'Huifu production safety reminder': 'Huifu production safety reminder',
    'Only a signature-verified asynchronous notification can complete an order. The browser never credits quota, and the same notification may be retried many times.':
      'Only a signature-verified asynchronous notification can complete an order. The browser never credits quota, and the same notification may be retried many times.',
    'Enable official Huifu': 'Enable official Huifu',
    'Adds a Huifu cashier method: the top-up page redirects to the DouGong cashier, where users pay with WeChat, Alipay or UnionPay.':
      'Adds a Huifu cashier method: the top-up page redirects to the DouGong cashier, where users pay with WeChat, Alipay or UnionPay.',
    'Huifu Merchant No.': 'Huifu Merchant No.',
    'The huifu_id issued when the merchant was onboarded.':
      'The huifu_id issued when the merchant was onboarded.',
    'Huifu Product ID': 'Huifu Product ID',
    'The product_id assigned by Huifu, for example YYZY.':
      'The product_id assigned by Huifu, for example YYZY.',
    'Huifu Cashier Project ID': 'Huifu Cashier Project ID',
    'Create an H5/PC cashier project in the DouGong console and paste its project_id here.':
      'Create an H5/PC cashier project in the DouGong console and paste its project_id here.',
    'Huifu Notify URL': 'Huifu Notify URL',
    'Leave empty to use the default callback address. This address must be reachable from the public internet.':
      'Leave empty to use the default callback address. This address must be reachable from the public internet.',
    'Huifu Merchant Private Key': 'Huifu Merchant Private Key',
    'RSA private key (base64 PKCS8) used to sign the order request.':
      'RSA private key (base64 PKCS8) used to sign the order request.',
    'Huifu Platform Public Key': 'Huifu Platform Public Key',
    'Huifu platform public key (base64 X509) used to verify the payment notification.':
      'Huifu platform public key (base64 X509) used to verify the payment notification.',
    'Huifu Return URL': 'Huifu Return URL',
    'Where the browser lands after the cashier closes. Leave empty to use the local payment history page.':
      'Where the browser lands after the cashier closes. Leave empty to use the local payment history page.',
  },
  zh: {
    'Huifu Official': '汇付官方',
    'Huifu Official Gateway': '汇付官方收银台',
    'Direct Huifu (DouGong) unified cashier for the web checkout; keep disabled until the merchant number, product ID, cashier project ID and both keys are verified.':
      '汇付斗拱「统一收银台」直连；商户号、产品号、收银台项目号与两把密钥核实前请保持关闭。',
    'Huifu production safety reminder': '汇付生产安全提示',
    'Only a signature-verified asynchronous notification can complete an order. The browser never credits quota, and the same notification may be retried many times.':
      '只有验签通过的异步通知才能完成订单；浏览器回跳绝不入账，同一笔通知可能被重试多次。',
    'Enable official Huifu': '启用汇付官方收银台',
    'Adds a Huifu cashier method: the top-up page redirects to the DouGong cashier, where users pay with WeChat, Alipay or UnionPay.':
      '新增汇付收银台支付方式：充值页跳转到斗拱收银台，用户可用微信、支付宝或云闪付付款。',
    'Huifu Merchant No.': '汇付商户号',
    'The huifu_id issued when the merchant was onboarded.':
      '商户进件时由汇付分配的 huifu_id。',
    'Huifu Product ID': '汇付产品号',
    'The product_id assigned by Huifu, for example YYZY.':
      '汇付分配的产品号，例如 YYZY。',
    'Huifu Cashier Project ID': '汇付收银台项目号',
    'Create an H5/PC cashier project in the DouGong console and paste its project_id here.':
      '在斗拱控台创建 H5/PC 收银台项目，把项目号填在这里。',
    'Huifu Notify URL': '汇付异步通知地址',
    'Leave empty to use the default callback address. This address must be reachable from the public internet.':
      '留空则使用默认回调地址；该地址必须能被公网访问。',
    'Huifu Merchant Private Key': '汇付商户私钥',
    'RSA private key (base64 PKCS8) used to sign the order request.':
      '用于对下单报文加签的 RSA 私钥（base64 PKCS8）。',
    'Huifu Platform Public Key': '汇付平台公钥',
    'Huifu platform public key (base64 X509) used to verify the payment notification.':
      '用于验签支付通知的汇付平台公钥（base64 X509）。',
    'Huifu Return URL': '汇付支付完成回跳地址',
    'Where the browser lands after the cashier closes. Leave empty to use the local payment history page.':
      '收银台关闭后浏览器回跳的地址；留空则回到本地充值记录页。',
  },
  ja: {
    'Huifu Official': 'Huifu 公式',
    'Huifu Official Gateway': 'Huifu 公式ゲートウェイ',
    'Direct Huifu (DouGong) unified cashier for the web checkout; keep disabled until the merchant number, product ID, cashier project ID and both keys are verified.':
      'Huifu（DouGong）統一レジをウェブ決済に接続します。加盟店番号、製品番号、レジプロジェクト ID、2 つの鍵がすべて確認できるまで無効のままにしてください。',
    'Huifu production safety reminder': 'Huifu 本番運用の注意',
    'Only a signature-verified asynchronous notification can complete an order. The browser never credits quota, and the same notification may be retried many times.':
      '署名検証に成功した非同期通知のみが注文を完了させます。ブラウザでは-absorbed never credit quota せず、同じ通知が何度も再送されることがあります。',
    'Enable official Huifu': 'Huifu 公式を有効にする',
    'Adds a Huifu cashier method: the top-up page redirects to the DouGong cashier, where users pay with WeChat, Alipay or UnionPay.':
      'Huifu レジ決済方法を追加します。チャージページは DouGong レジへ遷移し、ユーザーは WeChat・Alipay・UnionPay で支払えます。',
    'Huifu Merchant No.': 'Huifu 加盟店番号',
    'The huifu_id issued when the merchant was onboarded.':
      '店舗登録時に Huifu から発行された huifu_id です。',
    'Huifu Product ID': 'Huifu 製品番号',
    'The product_id assigned by Huifu, for example YYZY.':
      'Huifu が割り当てた product_id（例：YYZY）。',
    'Huifu Cashier Project ID': 'Huifu レジプロジェクト ID',
    'Create an H5/PC cashier project in the DouGong console and paste its project_id here.':
      'DouGong コンソールで H5/PC レジプロジェクトを作成し、その project_id をここに入力します。',
    'Huifu Notify URL': 'Huifu 通知 URL',
    'Leave empty to use the default callback address. This address must be reachable from the public internet.':
      '空欄の場合は既定のコールバックアドレスを使用します。このアドレスはインターネットから到達できる必要があります。',
    'Huifu Merchant Private Key': 'Huifu 加盟店秘密鍵',
    'RSA private key (base64 PKCS8) used to sign the order request.':
      '注文リクエストの署名に使う RSA 秘密鍵（base64 PKCS8）。',
    'Huifu Platform Public Key': 'Huifu プラットフォーム公開鍵',
    'Huifu platform public key (base64 X509) used to verify the payment notification.':
      '決済通知の署名検証に使う Huifu プラットフォーム公開鍵（base64 X509）。',
    'Huifu Return URL': 'Huifu 戻り URL',
    'Where the browser lands after the cashier closes. Leave empty to use the local payment history page.':
      'レジを閉じた後にブラウザが戻る先です。空欄の場合はローカルの支払い履歴ページになります。',
  },
  ru: {
    'Huifu Official': 'Huifu (официальный)',
    'Huifu Official Gateway': 'Официальный шлюз Huifu',
    'Direct Huifu (DouGong) unified cashier for the web checkout; keep disabled until the merchant number, product ID, cashier project ID and both keys are verified.':
      'Прямое подключение единой кассы Huifu (DouGong) для оплаты на сайте; не включайте, пока не проверены номер мерчанта, product ID, ID проекта кассы и оба ключа.',
    'Huifu production safety reminder': 'Напоминание по безопасности Huifu',
    'Only a signature-verified asynchronous notification can complete an order. The browser never credits quota, and the same notification may be retried many times.':
      'Заказ может завершить только асинхронное уведомление с верной подписью. Браузер никогда не начисляет квоту, одно и то же уведомление может приходить много раз.',
    'Enable official Huifu': 'Включить официальный Huifu',
    'Adds a Huifu cashier method: the top-up page redirects to the DouGong cashier, where users pay with WeChat, Alipay or UnionPay.':
      'Добавляет способ оплаты через кассу Huifu: страница пополнения перенаправляет на кассу DouGong, где пользователь платит WeChat, Alipay или UnionPay.',
    'Huifu Merchant No.': 'Номер мерчанта Huifu',
    'The huifu_id issued when the merchant was onboarded.':
      'huifu_id, выданный при подключении мерчанта.',
    'Huifu Product ID': 'Product ID Huifu',
    'The product_id assigned by Huifu, for example YYZY.':
      'product_id, назначенный Huifu, например YYZY.',
    'Huifu Cashier Project ID': 'ID проекта кассы Huifu',
    'Create an H5/PC cashier project in the DouGong console and paste its project_id here.':
      'Создайте проект кассы H5/PC в консоли DouGong и вставьте его project_id сюда.',
    'Huifu Notify URL': 'URL уведомлений Huifu',
    'Leave empty to use the default callback address. This address must be reachable from the public internet.':
      'Оставьте пустым, чтобы использовать адрес по умолчанию. Он должен быть доступен из интернета.',
    'Huifu Merchant Private Key': 'Секретный ключ мерчанта Huifu',
    'RSA private key (base64 PKCS8) used to sign the order request.':
      'RSA-закрытый ключ (base64 PKCS8) для подписи запроса заказа.',
    'Huifu Platform Public Key': 'Открытый ключ платформы Huifu',
    'Huifu platform public key (base64 X509) used to verify the payment notification.':
      'Открытый ключ платформы Huifu (base64 X509) для проверки подписи уведомления об оплате.',
    'Huifu Return URL': 'URL возврата Huifu',
    'Where the browser lands after the cashier closes. Leave empty to use the local payment history page.':
      'Куда браузер попадёт после закрытия кассы. Оставьте пустым, чтобы вернуться на локальную страницу истории платежей.',
  },
  fr: {
    'Huifu Official': 'Huifu officiel',
    'Huifu Official Gateway': 'Passerelle Huifu officielle',
    'Direct Huifu (DouGong) unified cashier for the web checkout; keep disabled until the merchant number, product ID, cashier project ID and both keys are verified.':
      'Caisses unifiée Huifu (DouGong) en direct pour le paiement web ; laissez désactivé jusqu’à ce que le numéro de marchand, l’ID de produit, l’ID de projet de caisse et les deux clés soient vérifiés.',
    'Huifu production safety reminder': 'Rappel de sécurité Huifu en production',
    'Only a signature-verified asynchronous notification can complete an order. The browser never credits quota, and the same notification may be retried many times.':
      'Seule une notification asynchrone dont la signature est vérifiée peut valider une commande. Le navigateur n’ajoute jamais de quota et la même notification peut être renvoyée plusieurs fois.',
    'Enable official Huifu': 'Activer Huifu officiel',
    'Adds a Huifu cashier method: the top-up page redirects to the DouGong cashier, where users pay with WeChat, Alipay or UnionPay.':
      'Ajoute un moyen de paiement par caisse Huifu : la page de recharge redirige vers la caisse DouGong, où l’utilisateur paie avec WeChat, Alipay ou UnionPay.',
    'Huifu Merchant No.': 'N° de marchand Huifu',
    'The huifu_id issued when the merchant was onboarded.':
      'Le huifu_id attribué lors de l’adhésion du marchand.',
    'Huifu Product ID': 'ID produit Huifu',
    'The product_id assigned by Huifu, for example YYZY.':
      'Le product_id attribué par Huifu, par exemple YYZY.',
    'Huifu Cashier Project ID': 'ID de projet de caisse Huifu',
    'Create an H5/PC cashier project in the DouGong console and paste its project_id here.':
      'Créez un projet de caisse H5/PC dans la console DouGong et collez son project_id ici.',
    'Huifu Notify URL': 'URL de notification Huifu',
    'Leave empty to use the default callback address. This address must be reachable from the public internet.':
      'Laissez vide pour utiliser l’adresse de rappel par défaut. Elle doit être joignable depuis Internet.',
    'Huifu Merchant Private Key': 'Clé privée marchand Huifu',
    'RSA private key (base64 PKCS8) used to sign the order request.':
      'Clé privée RSA (base64 PKCS8) servant à signer la requête de commande.',
    'Huifu Platform Public Key': 'Clé publique de la plateforme Huifu',
    'Huifu platform public key (base64 X509) used to verify the payment notification.':
      'Clé publique de la plateforme Huifu (base64 X509) servant à vérifier la notification de paiement.',
    'Huifu Return URL': 'URL de retour Huifu',
    'Where the browser lands after the cashier closes. Leave empty to use the local payment history page.':
      'Où le navigateur atterrit après la fermeture de la caisse. Laissez vide pour revenir à l’historique local des paiements.',
  },
  vi: {
    'Huifu Official': 'Huifu chính thức',
    'Huifu Official Gateway': 'Cổng thanh toán Huifu chính thức',
    'Direct Huifu (DouGong) unified cashier for the web checkout; keep disabled until the merchant number, product ID, cashier project ID and both keys are verified.':
      'Kết nối trực tiếp quầy thuống hợp nhất Huifu (DouGong) cho thanh toán trên web; giữ nguyên tắt cho đến khi đã kiểm tra số đại lý, product ID, project ID của quầy và cả hai khóa.',
    'Huifu production safety reminder': 'Lưu ý an toàn khi dùng Huifu chính thức',
    'Only a signature-verified asynchronous notification can complete an order. The browser never credits quota, and the same notification may be retried many times.':
      'Chỉ thông báo bất đồng bộ đã xác thực chữ ký mới hoàn tất đơn hàng. Trình duyệt không bao giờ cộng quota và cùng một thông báo có thể được gửi lại nhiều lần.',
    'Enable official Huifu': 'Bật Huifu chính thức',
    'Adds a Huifu cashier method: the top-up page redirects to the DouGong cashier, where users pay with WeChat, Alipay or UnionPay.':
      'Thêm phương thức thanh toán qua quầy Huifu: trang nạp tiền chuyển tới quầy DouGong, nơi người dùng trả bằng WeChat, Alipay hoặc UnionPay.',
    'Huifu Merchant No.': 'Số đại lý Huifu',
    'The huifu_id issued when the merchant was onboarded.':
      'huifu_id do Huifu cấp khi đại lý được đăng ký.',
    'Huifu Product ID': 'Product ID của Huifu',
    'The product_id assigned by Huifu, for example YYZY.':
      'product_id do Huifu chỉ định, ví dụ YYZY.',
    'Huifu Cashier Project ID': 'Project ID của quầy Huifu',
    'Create an H5/PC cashier project in the DouGong console and paste its project_id here.':
      'Tạo dự án quầy H5/PC trong bảng điều khiển DouGong và dán project_id vào đây.',
    'Huifu Notify URL': 'URL thông báo Huifu',
    'Leave empty to use the default callback address. This address must be reachable from the public internet.':
      'Để trống để dùng địa chỉ callback mặc định. Địa chỉ này phải truy cập được từ Internet.',
    'Huifu Merchant Private Key': 'Khóa riêng tư của đại lý Huifu',
    'RSA private key (base64 PKCS8) used to sign the order request.':
      'Khóa riêng RSA (base64 PKCS8) dùng để ký yêu cầu đặt hàng.',
    'Huifu Platform Public Key': 'Khóa công khai nền tảng Huifu',
    'Huifu platform public key (base64 X509) used to verify the payment notification.':
      'Khóa công khai nền tảng Huifu (base64 X509) dùng để xác thực thông báo thanh toán.',
    'Huifu Return URL': 'URL quay lại Huifu',
    'Where the browser lands after the cashier closes. Leave empty to use the local payment history page.':
      'Nơi trình duyệt dừng lại sau khi đóng quầy. Để trống để dùng trang lịch sử thanh toán cục bộ.',
  },
}

for (const [locale, entries] of Object.entries(additions)) {
  const file = `src/i18n/locales/${locale}.json`
  const raw = fs.readFileSync(file, 'utf8')
  const parsed = JSON.parse(raw)
  const root = parsed.translation

  // 只插入还不存在的键
  const pending = Object.entries(entries).filter(([k]) => !(k in root))
  if (pending.length === 0) {
    console.log(`[${locale}] 全部已存在，跳过`)
    continue
  }

  const lines = raw.split('\n')
  const anchor = lines.findIndex((l) => /^\s*"translation"\s*:\s*\{/.test(l))
  if (anchor < 0) throw new Error(`${locale}: 找不到 translation 锚点`)

  const indent = (lines[anchor].match(/^\s*/) ?? [''])[0] + '  '
  const inserted = pending.map(
    ([k, v]) => `${indent}${JSON.stringify(k)}: ${JSON.stringify(v)},`
  )
  lines.splice(anchor + 1, 0, ...inserted)

  const out = lines.join('\n')
  const check = JSON.parse(out)
  for (const [k, v] of pending) {
    if (check.translation[k] !== v)
      throw new Error(`${locale}: 键写入失败 ${k}`)
  }

  fs.writeFileSync(file, out, 'utf8')
  console.log(`[${locale}] inserted ${pending.length} keys`)
}
