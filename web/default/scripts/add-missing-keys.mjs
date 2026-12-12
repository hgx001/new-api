import fs from 'node:fs/promises'
import path from 'node:path'

const LOCALES_DIR = path.resolve('src/i18n/locales')

// 语言包只能逐行文本插入（见 web/default/AGENTS.md 3.1）：
// 整文件 JSON round-trip 会把 \uXXXX 转义键还原成字面键，并重排全部键，
// 产生上千行噪声 diff。下面的实现定位 translation 锚点后按行插入。
const newKeys = {
  en: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.',
    'Payment Summary': 'Payment Summary',
    'Review the amount and pick a payment method':
      'Review the amount and pick a payment method',
    'Credited automatically after payment':
      'Credited automatically after payment',
    'Secure checkout, no extra fees': 'Secure checkout, no extra fees',
    'Every order is traceable in billing history':
      'Every order is traceable in billing history',
    'Supports WeChat, Alipay and UnionPay':
      'Supports WeChat, Alipay and UnionPay',
    'Pay with your Alipay account': 'Pay with your Alipay account',
    'Scan and pay with WeChat Pay': 'Scan and pay with WeChat Pay',
    'International cards accepted': 'International cards accepted',
    'Bank card and crypto payments': 'Bank card and crypto payments',
    'Global payment methods': 'Global payment methods',
  },
  zh: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      '带参考视频，或参考图超过 10 张、参考音频超过 5 段的请求，留在有赞渠道执行。',
    'Payment Summary': '支付摘要',
    'Review the amount and pick a payment method': '确认金额并选择支付方式',
    'Credited automatically after payment': '支付成功后额度自动到账',
    'Secure checkout, no extra fees': '安全结算，无额外费用',
    'Every order is traceable in billing history':
      '每笔订单都可在账单历史中查询',
    'Supports WeChat, Alipay and UnionPay': '支持微信、支付宝与云闪付',
    'Pay with your Alipay account': '使用支付宝账户付款',
    'Scan and pay with WeChat Pay': '微信扫码支付',
    'International cards accepted': '支持境外银行卡',
    'Bank card and crypto payments': '支持银行卡与加密货币支付',
    'Global payment methods': '全球支付方式',
  },
  fr: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Les requêtes contenant une vidéo de référence, ou plus de 10 images ou 5 audios de référence, restent sur le canal Youzan.',
    'Payment Summary': 'Récapitulatif du paiement',
    'Review the amount and pick a payment method':
      'Vérifiez le montant et choisissez un moyen de paiement',
    'Credited automatically after payment':
      'Crédité automatiquement après le paiement',
    'Secure checkout, no extra fees':
      'Paiement sécurisé, sans frais supplémentaires',
    'Every order is traceable in billing history':
      'Chaque commande est consultable dans l’historique de facturation',
    'Supports WeChat, Alipay and UnionPay':
      'Prend en charge WeChat, Alipay et UnionPay',
    'Pay with your Alipay account': 'Payez avec votre compte Alipay',
    'Scan and pay with WeChat Pay': 'Scannez et payez avec WeChat Pay',
    'International cards accepted': 'Cartes internationales acceptées',
    'Bank card and crypto payments':
      'Paiement par carte bancaire ou cryptomonnaie',
    'Global payment methods': 'Modes de paiement internationaux',
  },
  ja: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      '参考動画を含む場合、または参考画像が 10 枚超・参考音声が 5 本超の場合は Youzan チャネルに留まります。',
    'Payment Summary': 'お支払い内容',
    'Review the amount and pick a payment method':
      '金額をご確認のうえ、お支払い方法を選んでください',
    'Credited automatically after payment':
      'お支払いの完了後に自動で入金されます',
    'Secure checkout, no extra fees': '安全な決済、追加費用なし',
    'Every order is traceable in billing history':
      'すべての注文は請求履歴から確認できます',
    'Supports WeChat, Alipay and UnionPay': 'WeChat・Alipay・UnionPay に対応',
    'Pay with your Alipay account': 'Alipay アカウントで支払う',
    'Scan and pay with WeChat Pay': 'WeChat Pay をスキャンして支払う',
    'International cards accepted': '海外カードも利用可能です',
    'Bank card and crypto payments': 'クレジットカードと暗号資産に対応',
    'Global payment methods': '世界の支払い方法',
  },
  ru: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Запросы с референсным видео, а также с более чем 10 изображениями или 5 аудио остаются на канале Youzan.',
    'Payment Summary': 'Сводка платежа',
    'Review the amount and pick a payment method':
      'Проверьте сумму и выберите способ оплаты',
    'Credited automatically after payment':
      'Зачисление происходит автоматически после оплаты',
    'Secure checkout, no extra fees':
      'Безопасная оплата без дополнительных комиссий',
    'Every order is traceable in billing history':
      'Каждый заказ виден в истории платежей',
    'Supports WeChat, Alipay and UnionPay':
      'Поддерживаются WeChat, Alipay и UnionPay',
    'Pay with your Alipay account': 'Оплата счётом Alipay',
    'Scan and pay with WeChat Pay': 'Сканирование и оплата через WeChat Pay',
    'International cards accepted': 'Принимаются зарубежные карты',
    'Bank card and crypto payments':
      'Оплата банковской картой или криптовалютой',
    'Global payment methods': 'Международные способы оплаты',
  },
  vi: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Yêu cầu có video tham chiếu, hoặc hơn 10 ảnh hay 5 âm thanh tham chiếu, sẽ ở lại kênh Youzan.',
    'Payment Summary': 'Tóm tắt thanh toán',
    'Review the amount and pick a payment method':
      'Kiểm tra số tiền và chọn phương thức thanh toán',
    'Credited automatically after payment':
      'Số dư được cộng tự động sau khi thanh toán',
    'Secure checkout, no extra fees': 'Thanh toán an toàn, không thu phí thêm',
    'Every order is traceable in billing history':
      'Mọi đơn hàng đều tra cứu được trong lịch sử thanh toán',
    'Supports WeChat, Alipay and UnionPay': 'Hỗ trợ WeChat, Alipay và UnionPay',
    'Pay with your Alipay account': 'Thanh toán bằng tài khoản Alipay',
    'Scan and pay with WeChat Pay': 'Quét mã và thanh toán qua WeChat Pay',
    'International cards accepted': 'Chấp nhận thẻ quốc tế',
    'Bank card and crypto payments':
      'Thanh toán bằng thẻ ngân hàng hoặc tiền mã hóa',
    'Global payment methods': 'Phương thức thanh toán toàn cầu',
  },
}

async function main() {
  let totalAdded = 0

  for (const [locale, trans] of Object.entries(newKeys)) {
    const filePath = path.join(LOCALES_DIR, `${locale}.json`)
    const raw = await fs.readFile(filePath, 'utf8')
    const parsed = JSON.parse(raw)

    // 已存在且值相同的键跳过；已存在但值不同的键也要写回（行内替换）。
    const pending = []
    const updates = []
    for (const [key, value] of Object.entries(trans)) {
      if (!Object.hasOwn(parsed.translation, key)) {
        pending.push([key, value])
      } else if (parsed.translation[key] !== value) {
        updates.push([key, value])
      }
    }

    if (pending.length === 0 && updates.length === 0) {
      console.log(`${locale}: 0 translations applied`)
      continue
    }

    const lines = raw.split('\n')
    const anchor = lines.findIndex((l) => /^\s*"translation"\s*:\s*\{/.test(l))
    if (anchor < 0) throw new Error(`${locale}: 找不到 translation 锚点`)
    const indent = `${(lines[anchor].match(/^\s*/) ?? [''])[0]}  `

    // 逐行改值：定位该键所在行并整行替换，保持其它行原样。
    for (const [key, value] of updates) {
      const needle = `${indent}${JSON.stringify(key)}:`
      const idx = lines.findIndex((l) => l.startsWith(needle))
      if (idx < 0) {
        throw new Error(`${locale}: 找不到待更新的键 ${key}`)
      }
      lines[idx] = `${indent}${JSON.stringify(key)}: ${JSON.stringify(value)},`
    }

    // 逐行插入新键：插在 translation 锚点之后，避免重排既有键。
    if (pending.length > 0) {
      const inserted = pending.map(
        ([k, v]) => `${indent}${JSON.stringify(k)}: ${JSON.stringify(v)},`
      )
      lines.splice(anchor + 1, 0, ...inserted)
    }

    const out = lines.join('\n')
    const check = JSON.parse(out)
    for (const [key, value] of [...pending, ...updates]) {
      if (check.translation[key] !== value) {
        throw new Error(`${locale}: 键写入失败 ${key}`)
      }
    }
    await fs.writeFile(filePath, out, 'utf8')

    const count = pending.length + updates.length
    console.log(`${locale}: ${count} translations applied`)
    totalAdded += count
  }

  console.log(`
Total: ${totalAdded} translations applied`)
}

main().catch((err) => {
  console.error(err)
  process.exitCode = 1
})
