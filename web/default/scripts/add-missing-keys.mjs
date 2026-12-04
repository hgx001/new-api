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
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.',
  },
  zh: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      '带参考视频，或参考图超过 10 张、参考音频超过 5 段的请求，留在有赞渠道执行。',
  },
  fr: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Les requêtes contenant une vidéo de référence, ou plus de 10 images ou 5 audios de référence, restent sur le canal Youzan.',
  },
  ja: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      '参考動画を含む場合、または参考画像が 10 枚超・参考音声が 5 本超の場合は Youzan チャネルに留まります。',
  },
  ru: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Запросы с референсным видео, а также с более чем 10 изображениями или 5 аудио остаются на канале Youzan.',
  },
  vi: {
    'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.':
      'Yêu cầu có video tham chiếu, hoặc hơn 10 ảnh hay 5 âm thanh tham chiếu, sẽ ở lại kênh Youzan.',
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
