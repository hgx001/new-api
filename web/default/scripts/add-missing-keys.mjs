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
    'Max reroutes per day': 'Max reroutes per day',
    'Leave empty for no limit': 'Leave empty for no limit',
    'No limit': 'No limit',
    'Only reroute videos of at least (seconds)':
      'Only reroute videos of at least (seconds)',
    'Only reroute videos of at most (seconds)':
      'Only reroute videos of at most (seconds)',
    'Empty means no lower bound': 'Empty means no lower bound',
    'Empty means no upper bound': 'Empty means no upper bound',
    'Reroute limits saved': 'Reroute limits saved',
    'Minimum seconds must not exceed maximum seconds':
      'Minimum seconds must not exceed maximum seconds',
    'Enter a non-negative integer, or leave it empty for no limit':
      'Enter a non-negative integer, or leave it empty for no limit',
    'Rerouted {{routed}}/{{max}} today, {{remaining}} left':
      'Rerouted {{routed}}/{{max}} today, {{remaining}} left',
    'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time':
      'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time',
    'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.':
      'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.',
    'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.':
      'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.',
  },
  zh: {
    'Max reroutes per day': '每日最多改派条数',
    'Leave empty for no limit': '留空表示不限',
    'No limit': '不限',
    'Only reroute videos of at least (seconds)': '只改派时长不少于（秒）',
    'Only reroute videos of at most (seconds)': '只改派时长不超过（秒）',
    'Empty means no lower bound': '留空表示不限下限',
    'Empty means no upper bound': '留空表示不限上限',
    'Reroute limits saved': '改派限制已保存',
    'Minimum seconds must not exceed maximum seconds': '最小秒数不能大于最大秒数',
    'Enter a non-negative integer, or leave it empty for no limit':
      '请输入非负整数，留空表示不限',
    'Rerouted {{routed}}/{{max}} today, {{remaining}} left':
      '今日已改派 {{routed}}/{{max}} 条，还可改派 {{remaining}} 条',
    'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time':
      '今日额度已用完（{{routed}}/{{max}}），请求留在有赞渠道，北京时间 02:00 恢复',
    'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.':
      '每日计数在北京时间凌晨 02:00 重置，与豆包额度恢复同一时刻。',
    'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.':
      '时长不在窗口内、或当日额度已用完的请求，留在有赞渠道执行。',
  },
  fr: {
    'Max reroutes per day': 'Nombre maximal de redirections par jour',
    'Leave empty for no limit': 'Laisser vide pour aucune limite',
    'No limit': 'Sans limite',
    'Only reroute videos of at least (seconds)':
      "Rediriger uniquement les vidéos d'au moins (secondes)",
    'Only reroute videos of at most (seconds)':
      "Rediriger uniquement les vidéos d'au plus (secondes)",
    'Empty means no lower bound': 'Vide signifie aucune limite basse',
    'Empty means no upper bound': 'Vide signifie aucune limite haute',
    'Reroute limits saved': 'Limites de redirection enregistrées',
    'Minimum seconds must not exceed maximum seconds':
      'La durée minimale ne peut pas dépasser la durée maximale',
    'Enter a non-negative integer, or leave it empty for no limit':
      'Saisissez un entier positif ou nul, ou laissez vide pour aucune limite',
    'Rerouted {{routed}}/{{max}} today, {{remaining}} left':
      "{{routed}}/{{max}} redirigées aujourd'hui, {{remaining}} restantes",
    'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time':
      "Quota quotidien épuisé ({{routed}}/{{max}}) ; les requêtes restent sur le canal Youzan jusqu'à 02:00 (heure de Pékin)",
    'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.':
      'Le compteur quotidien est réinitialisé à 02:00 (heure de Pékin), au même moment que le quota de Doubao.',
    'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.':
      'Les requêtes hors de la fenêtre de durée, ou après épuisement du quota quotidien, restent sur le canal Youzan.',
  },
  ja: {
    'Max reroutes per day': '1日の最大振り分け件数',
    'Leave empty for no limit': '空欄の場合は無制限',
    'No limit': '無制限',
    'Only reroute videos of at least (seconds)': '次の秒数以上の動画のみ振り分ける（秒）',
    'Only reroute videos of at most (seconds)': '次の秒数以下の動画のみ振り分ける（秒）',
    'Empty means no lower bound': '空欄の場合は下限なし',
    'Empty means no upper bound': '空欄の場合は上限なし',
    'Reroute limits saved': '振り分け制限を保存しました',
    'Minimum seconds must not exceed maximum seconds':
      '最小秒数は最大秒数を超えられません',
    'Enter a non-negative integer, or leave it empty for no limit':
      '0以上の整数を入力してください。空欄の場合は無制限です',
    'Rerouted {{routed}}/{{max}} today, {{remaining}} left':
      '本日 {{routed}}/{{max}} 件振り分け済み、残り {{remaining}} 件',
    'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time':
      '本日の上限に達しました（{{routed}}/{{max}}）。リクエストは北京時間 02:00 まで Youzan チャネルに留まります',
    'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.':
      '毎日のカウントは北京時間 02:00 にリセットされます（Doubao のクォータ回復と同じ時刻）。',
    'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.':
      '時間範囲外、または本日の上限に達した後のリクエストは Youzan チャネルで処理されます。',
  },
  ru: {
    'Max reroutes per day': 'Максимум перенаправлений в день',
    'Leave empty for no limit': 'Оставьте пустым, если без ограничений',
    'No limit': 'Без ограничений',
    'Only reroute videos of at least (seconds)':
      'Перенаправлять только видео длительностью не менее (секунд)',
    'Only reroute videos of at most (seconds)':
      'Перенаправлять только видео длительностью не более (секунд)',
    'Empty means no lower bound': 'Пусто означает без нижней границы',
    'Empty means no upper bound': 'Пусто означает без верхней границы',
    'Reroute limits saved': 'Ограничения перенаправления сохранены',
    'Minimum seconds must not exceed maximum seconds':
      'Минимальная длительность не может превышать максимальную',
    'Enter a non-negative integer, or leave it empty for no limit':
      'Введите неотрицательное целое число или оставьте пустым для отсутствия ограничения',
    'Rerouted {{routed}}/{{max}} today, {{remaining}} left':
      'Сегодня перенаправлено {{routed}}/{{max}}, осталось {{remaining}}',
    'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time':
      'Дневная квота исчерпана ({{routed}}/{{max}}); запросы остаются на канале Youzan до 02:00 по пекинскому времени',
    'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.':
      'Дневной счётчик сбрасывается в 02:00 по пекинскому времени — тогда же восстанавливается квота Doubao.',
    'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.':
      'Запросы вне диапазона длительности или после исчерпания дневной квоты остаются на канале Youzan.',
  },
  vi: {
    'Max reroutes per day': 'Số lần chuyển hướng tối đa mỗi ngày',
    'Leave empty for no limit': 'Để trống nếu không giới hạn',
    'No limit': 'Không giới hạn',
    'Only reroute videos of at least (seconds)':
      'Chỉ chuyển hướng video dài ít nhất (giây)',
    'Only reroute videos of at most (seconds)':
      'Chỉ chuyển hướng video dài tối đa (giây)',
    'Empty means no lower bound': 'Để trống nghĩa là không có giới hạn dưới',
    'Empty means no upper bound': 'Để trống nghĩa là không có giới hạn trên',
    'Reroute limits saved': 'Đã lưu giới hạn chuyển hướng',
    'Minimum seconds must not exceed maximum seconds':
      'Số giây tối thiểu không được lớn hơn số giây tối đa',
    'Enter a non-negative integer, or leave it empty for no limit':
      'Nhập số nguyên không âm, hoặc để trống nếu không giới hạn',
    'Rerouted {{routed}}/{{max}} today, {{remaining}} left':
      'Hôm nay đã chuyển hướng {{routed}}/{{max}}, còn {{remaining}}',
    'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time':
      'Đã hết hạn mức hôm nay ({{routed}}/{{max}}); yêu cầu sẽ ở lại kênh Youzan đến 02:00 giờ Bắc Kinh',
    'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.':
      'Bộ đếm hằng ngày đặt lại lúc 02:00 giờ Bắc Kinh, cùng thời điểm Doubao khôi phục hạn mức của mình.',
    'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.':
      'Các yêu cầu ngoài khoảng thời lượng, hoặc sau khi hết hạn mức hằng ngày, sẽ ở lại kênh Youzan.',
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
