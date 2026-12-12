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
    // 自有品牌收银台
    Checkout: 'Checkout',
    'Secure Checkout': 'Secure Checkout',
    'Back to Wallet': 'Back to Wallet',
    'Loading checkout...': 'Loading checkout...',
    'Failed to load checkout': 'Failed to load checkout',
    'Order Number': 'Order Number',
    'Payment Countdown': 'Payment Countdown',
    Item: 'Item',
    Payee: 'Payee',
    'Scan to pay': 'Scan to pay',
    'Checkout unavailable': 'Checkout unavailable',
    'Your balance has been credited.': 'Your balance has been credited.',
    'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.':
      'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.',
    'Payment session expired': 'Payment session expired',
    'Please start a new payment.': 'Please start a new payment.',
    UnionPay: 'UnionPay',
    'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.':
      'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.',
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
    // 自有品牌收银台
    Checkout: '收银台',
    'Secure Checkout': '安全结算',
    'Back to Wallet': '返回钱包',
    'Loading checkout...': '正在加载收银台...',
    'Failed to load checkout': '获取收银台信息失败',
    'Order Number': '订单编号',
    'Payment Countdown': '支付剩余时间',
    Item: '商品',
    Payee: '收款方',
    'Scan to pay': '扫码支付',
    'Checkout unavailable': '收银台不可用',
    'Your balance has been credited.': '额度已到账。',
    'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.':
      '支付结果由支付服务商确认，付款成功后额度自动到账。',
    'Payment session expired': '支付会话已过期',
    'Please start a new payment.': '请重新发起支付。',
    UnionPay: '云闪付',
    'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.':
      '使用微信、支付宝或任意扫码工具扫描二维码，然后在收银台选择支付方式。',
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
    // 自有品牌收银台
    Checkout: 'Paiement',
    'Secure Checkout': 'Paiement sécurisé',
    'Back to Wallet': 'Retour au portefeuille',
    'Loading checkout...': 'Chargement du paiement...',
    'Failed to load checkout': 'Échec du chargement du paiement',
    'Order Number': 'Numéro de commande',
    'Payment Countdown': 'Temps restant',
    Item: 'Article',
    Payee: 'Bénéficiaire',
    'Scan to pay': 'Scannez pour payer',
    'Checkout unavailable': 'Paiement indisponible',
    'Your balance has been credited.': 'Votre solde a été crédité.',
    'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.':
      'Le paiement est confirmé par le prestataire. Votre solde est crédité automatiquement dès que le paiement aboutit.',
    'Payment session expired': 'Session de paiement expirée',
    'Please start a new payment.': 'Veuillez relancer un paiement.',
    UnionPay: 'UnionPay',
    'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.':
      'Scannez le code avec WeChat, Alipay ou tout autre lecteur, puis choisissez votre moyen de paiement.',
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
    // 自有品牌收银台
    Checkout: 'お支払い',
    'Secure Checkout': '安全な決済',
    'Back to Wallet': 'ウォレットに戻る',
    'Loading checkout...': '読み込み中...',
    'Failed to load checkout': '決済情報の読み込みに失敗しました',
    'Order Number': '注文番号',
    'Payment Countdown': '残り時間',
    Item: '商品',
    Payee: '受取先',
    'Scan to pay': 'スキャンして支払う',
    'Checkout unavailable': '決済画面を利用できません',
    'Your balance has been credited.': '残高が加算されました。',
    'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.':
      'お支払いの確認は決済事業者が行います。支払いが完了すると残高は自動で加算されます。',
    'Payment session expired': '決済セッションの有効期限が切れました',
    'Please start a new payment.': '新しい支払い手続きを開始してください。',
    UnionPay: 'UnionPay（銀聯）',
    'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.':
      'WeChat・Alipay もしくは他の読み取りアプリでQRコードを読み取り、決済画面で支払い方法を選んでください。',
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
    // 自有品牌收银台
    Checkout: 'Оплата',
    'Secure Checkout': 'Безопасная оплата',
    'Back to Wallet': 'Назад в кошелёк',
    'Loading checkout...': 'Загрузка страницы оплаты...',
    'Failed to load checkout': 'Не удалось загрузить страницу оплаты',
    'Order Number': 'Номер заказа',
    'Payment Countdown': 'Осталось времени',
    Item: 'Товар',
    Payee: 'Получатель',
    'Scan to pay': 'Отсканируйте для оплаты',
    'Checkout unavailable': 'Страница оплаты недоступна',
    'Your balance has been credited.': 'Баланс пополнен.',
    'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.':
      'Оплату подтверждает платёжный провайдер. Баланс пополняется автоматически после успешной оплаты.',
    'Payment session expired': 'Сессия платежа истекла',
    'Please start a new payment.': 'Начните новый платёж.',
    UnionPay: 'UnionPay (Юньфаньпэй)',
    'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.':
      'Отсканируйте код в WeChat, Alipay или любом другом приложении, затем выберите способ оплаты.',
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
    // 自有品牌收银台
    Checkout: 'Thanh toán',
    'Secure Checkout': 'Thanh toán an toàn',
    'Back to Wallet': 'Quay lại ví',
    'Loading checkout...': 'Đang tải trang thanh toán...',
    'Failed to load checkout': 'Không tải được trang thanh toán',
    'Order Number': 'Mã đơn hàng',
    'Payment Countdown': 'Thời gian còn lại',
    Item: 'Sản phẩm',
    Payee: 'Bên nhận',
    'Scan to pay': 'Quét mã để thanh toán',
    'Checkout unavailable': 'Trang thanh toán không khả dụng',
    'Your balance has been credited.': 'Số dư đã được cộng.',
    'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.':
      'Kết quả thanh toán do bên cung cấp dịch vụ xác nhận. Số dư được cộng tự động khi thanh toán thành công.',
    'Payment session expired': 'Phiên thanh toán đã hết hạn',
    'Please start a new payment.': 'Vui lòng bắt đầu giao dịch mới.',
    UnionPay: 'UnionPay',
    'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.':
      'Quét mã bằng WeChat, Alipay hoặc ứng dụng quét mã khác, rồi chọn phương thức thanh toán.',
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
