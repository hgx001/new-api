import fs from 'node:fs/promises'
import path from 'node:path'

const LOCALES_DIR = path.resolve('src/i18n/locales')

// Keep the same obfuscated-key escaping that scripts/sync-i18n.mjs applies,
// otherwise this script would silently de-obfuscate the key inside the file.
const OBFUSCATED_KEYS = [
  {
    runtime: ['footer', 'new' + 'api', 'projectAttributionSuffix'].join('.'),
    serialized: 'footer.new\u0061pi.projectAttributionSuffix',
  },
]

function stableStringify(obj) {
  let text = JSON.stringify(obj, null, 2)
  for (const key of OBFUSCATED_KEYS) {
    text = text.replaceAll(`"${key.runtime}":`, `"${key.serialized}":`)
  }
  return text + '\n'
}

const newKeys = {
  en: {
    'Reroute to T3-seedance-2.5-flash': 'Reroute to T3-seedance-2.5-flash',
    'Rerouted to T3-seedance-2.5-flash': 'Rerouted to T3-seedance-2.5-flash',
    'Flash reroute limits saved': 'Flash reroute limits saved',
    'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.':
      'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.',
    'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.':
      'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.',
    'Requests with more than 10 reference images, 5 reference videos or 5 reference audios stay on the Youzan channel.':
      'Requests with more than 10 reference images, 5 reference videos or 5 reference audios stay on the Youzan channel.',
  },
  zh: {
    'Reroute to T3-seedance-2.5-flash': '改派到 T3-seedance-2.5-flash',
    'Rerouted to T3-seedance-2.5-flash': '已改派到 T3-seedance-2.5-flash',
    'Flash reroute limits saved': 'flash 改派时长已保存',
    'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.':
      '与豆包改派互斥：打开这里会自动关闭豆包改派。',
    'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.':
      'flash 只出 720p：客户明确要 1080P 的请求留在有赞渠道执行。',
    'Requests with more than 10 reference images, 5 reference videos or 5 reference audios stay on the Youzan channel.':
      '参考图超过 10 张、参考视频超过 5 段或参考音频超过 5 段的请求，留在有赞渠道执行。',
  },
  fr: {
    'Reroute to T3-seedance-2.5-flash': 'Rediriger vers T3-seedance-2.5-flash',
    'Rerouted to T3-seedance-2.5-flash': 'Redirigé vers T3-seedance-2.5-flash',
    'Flash reroute limits saved': 'Limites de redirection flash enregistrées',
    'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.':
      "Exclusif avec la redirection Doubao : l'activer désactive la redirection Doubao.",
    'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.':
      'La cible flash ne produit que du 720p : les requêtes demandant explicitement du 1080P restent sur le canal Youzan.',
    'Requests with more than 10 reference images, 5 reference videos or 5 reference audios stay on the Youzan channel.':
      'Les requêtes avec plus de 10 images, 5 vidéos ou 5 audios de référence restent sur le canal Youzan.',
  },
  ja: {
    'Reroute to T3-seedance-2.5-flash': 'T3-seedance-2.5-flash へ振り分け',
    'Rerouted to T3-seedance-2.5-flash': 'T3-seedance-2.5-flash に振り分け済み',
    'Flash reroute limits saved': 'flash 振り分けの時間制限を保存しました',
    'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.':
      'Doubao への振り分けとは排他です。これをオンにすると Doubao 側はオフになります。',
    'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.':
      'flash は 720p のみ出力します。明示的に 1080P を指定したリクエストは Youzan チャネルに留まります。',
    'Requests with more than 10 reference images, 5 reference videos or 5 reference audios stay on the Youzan channel.':
      '参考画像が 10 枚超、参考動画が 5 本超、参考音声が 5 本超のリクエストは Youzan チャネルに留まります。',
  },
  ru: {
    'Reroute to T3-seedance-2.5-flash': 'Перенаправлять на T3-seedance-2.5-flash',
    'Rerouted to T3-seedance-2.5-flash': 'Перенаправлено на T3-seedance-2.5-flash',
    'Flash reroute limits saved': 'Ограничения перенаправления flash сохранены',
    'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.':
      'Взаимоисключающе с перенаправлением на Doubao: включение этого выключает Doubao.',
    'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.':
      'Цель flash выдаёт только 720p: запросы с явным 1080P остаются на канале Youzan.',
    'Requests with more than 10 reference images, 5 reference videos or 5 reference audios stay on the Youzan channel.':
      'Запросы с более чем 10 изображениями, 5 видео или 5 аудио остаются на канале Youzan.',
  },
  vi: {
    'Reroute to T3-seedance-2.5-flash': 'Chuyển hướng sang T3-seedance-2.5-flash',
    'Rerouted to T3-seedance-2.5-flash': 'Đã chuyển hướng sang T3-seedance-2.5-flash',
    'Flash reroute limits saved': 'Đã lưu giới hạn chuyển hướng flash',
    'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.':
      'Loại trừ lẫn nhau với chuyển hướng Doubao: bật mục này sẽ tắt chuyển hướng Doubao.',
    'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.':
      'Đích flash chỉ xuất 720p: các yêu cầu chỉ định rõ 1080P sẽ ở lại kênh Youzan.',
    'Requests with more than 10 reference images, 5 reference videos or 5 reference audios stay on the Youzan channel.':
      'Yêu cầu có hơn 10 ảnh, 5 video hoặc 5 âm thanh tham chiếu sẽ ở lại kênh Youzan.',
  },
}

async function main() {
  let totalAdded = 0

  for (const [locale, trans] of Object.entries(newKeys)) {
    const filePath = path.join(LOCALES_DIR, `${locale}.json`)
    const json = JSON.parse(await fs.readFile(filePath, 'utf8'))

    let count = 0
    for (const [key, value] of Object.entries(trans)) {
      if (!Object.prototype.hasOwnProperty.call(json.translation, key)) {
        json.translation[key] = value
        count++
      } else if (json.translation[key] !== value) {
        json.translation[key] = value
        count++
      }
    }

    if (count > 0) {
      json.translation = Object.fromEntries(
        Object.entries(json.translation).sort(([a], [b]) => a.localeCompare(b))
      )
      await fs.writeFile(filePath, stableStringify(json), 'utf8')
    }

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
