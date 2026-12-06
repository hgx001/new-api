import json

ENTRIES = {
 "en": {
  "This server model is not available right now": "This server model is not available right now",
  "No server model can be ordered at the moment": "No server model can be ordered at the moment",
  "Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.": "Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.",
  "Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.": "Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.",
  "Got it": "Got it",
  "Sales paused": "Sales paused",
  "Sales resumed": "Sales resumed",
  "Failed to update the sales switch": "Failed to update the sales switch",
  "Sales are paused: every model shows the unavailable notice when a customer tries to pay": "Sales are paused: every model shows the unavailable notice when a customer tries to pay",
  "Sales are open: customers can place orders normally": "Sales are open: customers can place orders normally",
  "Resume sales": "Resume sales",
  "Pause sales": "Pause sales",
 },
 "zh": {
  "This server model is not available right now": "\u6682\u65e0\u6b64\u578b\u53f7\u670d\u52a1\u5668\u53ef\u4ee5\u4f7f\u7528",
  "No server model can be ordered at the moment": "\u5f53\u524d\u6240\u6709\u670d\u52a1\u5668\u578b\u53f7\u5747\u5df2\u6682\u505c\u63a5\u5355",
  "Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.": "\u673a\u5668\u7531\u4eba\u5de5\u88c5\u673a\u6392\u671f\uff0c\u672c\u6279\u5e93\u5b58\u4ea4\u4ed8\u5b8c\u6bd5\u524d\u6682\u505c\u552e\u5356\u3002\u8bf7\u8054\u7cfb\u7ba1\u7406\u5458\u786e\u8ba4\u4f60\u8981\u7684\u578b\u53f7\u4f55\u65f6\u53ef\u4ee5\u4ea4\u4ed8\u3002",
  "Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.": "\u672c\u6b21\u672a\u6263\u4efb\u4f55\u8d39\u7528\uff0c\u4f60\u9009\u7684\u914d\u7f6e\u4f1a\u4fdd\u7559\uff0c\u6062\u590d\u552e\u5356\u540e\u53ef\u76f4\u63a5\u4e0b\u5355\u3002",
  "Got it": "\u77e5\u9053\u4e86",
  "Sales paused": "\u5df2\u6682\u505c\u552e\u5356",
  "Sales resumed": "\u5df2\u6062\u590d\u552e\u5356",
  "Failed to update the sales switch": "\u552e\u5356\u5f00\u5173\u66f4\u65b0\u5931\u8d25\uff0c\u8bf7\u7a0d\u540e\u91cd\u8bd5",
  "Sales are paused: every model shows the unavailable notice when a customer tries to pay": "\u5f53\u524d\u5df2\u505c\u552e\uff1a\u5ba2\u6237\u70b9\u300c\u652f\u4ed8\u300d\u65f6\uff0c\u6240\u6709\u578b\u53f7\u90fd\u4f1a\u770b\u5230\u300c\u6682\u65e0\u6b64\u578b\u53f7\u670d\u52a1\u5668\u53ef\u4ee5\u4f7f\u7528\u300d",
  "Sales are open: customers can place orders normally": "\u5f53\u524d\u6b63\u5e38\u552e\u5356\uff1a\u5ba2\u6237\u53ef\u4ee5\u6b63\u5e38\u4e0b\u5355",
  "Resume sales": "\u6062\u590d\u552e\u5356",
  "Pause sales": "\u6682\u505c\u552e\u5356",
 },
 "ja": {
  "This server model is not available right now": "\u3053\u306e\u30b5\u30fc\u30d0\u30fc\u6a5f\u7a2e\u306f\u73fe\u5728\u3054\u5229\u7528\u3044\u305f\u3060\u3051\u307e\u305b\u3093",
  "No server model can be ordered at the moment": "\u73fe\u5728\u3001\u3059\u3079\u3066\u306e\u6a5f\u7a2e\u3067\u53d7\u6ce8\u3092\u505c\u6b62\u3057\u3066\u3044\u307e\u3059",
  "Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.": "\u6a5f\u5668\u306f\u624b\u4f5c\u696d\u3067\u6e96\u5099\u3057\u3066\u3044\u308b\u305f\u3081\u3001\u6b21\u306e\u30ed\u30c3\u30c8\u306e\u6e96\u5099\u304c\u6574\u3046\u307e\u3067\u8ca9\u58f2\u3092\u505c\u6b62\u3057\u3066\u3044\u307e\u3059\u3002\u3054\u5e0c\u671b\u306e\u6a5f\u7a2e\u306e\u7d0d\u54c1\u6642\u671f\u306b\u3064\u3044\u3066\u306f\u7ba1\u7406\u8005\u306b\u304a\u554f\u3044\u5408\u308f\u305b\u304f\u3060\u3055\u3044\u3002",
  "Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.": "\u6599\u91d1\u306f\u767a\u751f\u3057\u3066\u3044\u307e\u305b\u3093\u3002\u9078\u629e\u3057\u305f\u69cb\u6210\u306f\u4fdd\u6301\u3055\u308c\u3001\u8ca9\u58f2\u518d\u958b\u5f8c\u306b\u305d\u306e\u307e\u307e\u6ce8\u6587\u3067\u304d\u307e\u3059\u3002",
  "Got it": "\u4e86\u89e3\u3057\u307e\u3057\u305f",
  "Sales paused": "\u8ca9\u58f2\u3092\u505c\u6b62\u3057\u307e\u3057\u305f",
  "Sales resumed": "\u8ca9\u58f2\u3092\u518d\u958b\u3057\u307e\u3057\u305f",
  "Failed to update the sales switch": "\u8ca9\u58f2\u30b9\u30a4\u30c3\u30c1\u306e\u66f4\u65b0\u306b\u5931\u6557\u3057\u307e\u3057\u305f\u3002\u3057\u3070\u3089\u304f\u3057\u3066\u304b\u3089\u518d\u8a66\u884c\u3057\u3066\u304f\u3060\u3055\u3044\u3002",
  "Sales are paused: every model shows the unavailable notice when a customer tries to pay": "\u8ca9\u58f2\u505c\u6b62\u4e2d\uff1a\u304a\u5ba2\u69d8\u304c\u300c\u652f\u6255\u3046\u300d\u3092\u62bc\u3059\u3068\u3001\u3059\u3079\u3066\u306e\u6a5f\u7a2e\u3067\u300c\u3053\u306e\u30b5\u30fc\u30d0\u30fc\u6a5f\u7a2e\u306f\u73fe\u5728\u3054\u5229\u7528\u3044\u305f\u3060\u3051\u307e\u305b\u3093\u300d\u3068\u8868\u793a\u3055\u308c\u307e\u3059",
  "Sales are open: customers can place orders normally": "\u901a\u5e38\u8ca9\u58f2\u4e2d\uff1a\u304a\u5ba2\u69d8\u306f\u901a\u5e38\u3069\u304a\u308a\u6ce8\u6587\u3067\u304d\u307e\u3059",
  "Resume sales": "\u8ca9\u58f2\u3092\u518d\u958b",
  "Pause sales": "\u8ca9\u58f2\u3092\u505c\u6b62",
 },
 "fr": {
  "This server model is not available right now": "Ce mod\u00e8le de serveur n'est pas disponible pour le moment",
  "No server model can be ordered at the moment": "Aucun mod\u00e8le de serveur ne peut \u00eatre command\u00e9 actuellement",
  "Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.": "Les machines sont pr\u00e9par\u00e9es manuellement ; la vente est suspendue jusqu'\u00e0 ce que le prochain lot soit pr\u00eat. Contactez l'admin pour savoir quand le mod\u00e8le souhait\u00e9 pourra \u00eatre livr\u00e9.",
  "Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.": "Aucun montant n'a \u00e9t\u00e9 d\u00e9bit\u00e9. Votre configuration est conserv\u00e9e et vous pourrez commander d\u00e8s la reprise des ventes.",
  "Got it": "Compris",
  "Sales paused": "Ventes suspendues",
  "Sales resumed": "Ventes reprises",
  "Failed to update the sales switch": "\u00c9chec de la mise \u00e0 jour de l'interrupteur de vente",
  "Sales are paused: every model shows the unavailable notice when a customer tries to pay": "Ventes suspendues : chaque mod\u00e8le affiche l'avis d'indisponibilit\u00e9 lorsqu'un client tente de payer",
  "Sales are open: customers can place orders normally": "Ventes ouvertes : les clients peuvent commander normalement",
  "Resume sales": "Reprendre les ventes",
  "Pause sales": "Suspendre les ventes",
 },
 "ru": {
  "This server model is not available right now": "\u042d\u0442\u0430 \u043c\u043e\u0434\u0435\u043b\u044c \u0441\u0435\u0440\u0432\u0435\u0440\u0430 \u0441\u0435\u0439\u0447\u0430\u0441 \u043d\u0435\u0434\u043e\u0441\u0442\u0443\u043f\u043d\u0430",
  "No server model can be ordered at the moment": "\u0421\u0435\u0439\u0447\u0430\u0441 \u043d\u0435\u043b\u044c\u0437\u044f \u0437\u0430\u043a\u0430\u0437\u0430\u0442\u044c \u043d\u0438 \u043e\u0434\u043d\u0443 \u043c\u043e\u0434\u0435\u043b\u044c \u0441\u0435\u0440\u0432\u0435\u0440\u0430",
  "Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.": "\u041c\u0430\u0448\u0438\u043d\u044b \u0433\u043e\u0442\u043e\u0432\u044f\u0442\u0441\u044f \u0432\u0440\u0443\u0447\u043d\u0443\u044e, \u043f\u043e\u044d\u0442\u043e\u043c\u0443 \u043f\u0440\u043e\u0434\u0430\u0436\u0438 \u043f\u0440\u0438\u043e\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d\u044b \u0434\u043e \u0433\u043e\u0442\u043e\u0432\u043d\u043e\u0441\u0442\u0438 \u0441\u043b\u0435\u0434\u0443\u044e\u0449\u0435\u0439 \u043f\u0430\u0440\u0442\u0438\u0438. \u0421\u0432\u044f\u0436\u0438\u0442\u0435\u0441\u044c \u0441 \u0430\u0434\u043c\u0438\u043d\u043e\u043c, \u0447\u0442\u043e\u0431\u044b \u0443\u0437\u043d\u0430\u0442\u044c, \u043a\u043e\u0433\u0434\u0430 \u043d\u0443\u0436\u043d\u0430\u044f \u043c\u043e\u0434\u0435\u043b\u044c \u0431\u0443\u0434\u0435\u0442 \u0434\u043e\u0441\u0442\u0443\u043f\u043d\u0430.",
  "Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.": "\u041e\u043f\u043b\u0430\u0442\u0430 \u043d\u0435 \u043f\u0440\u043e\u0438\u0437\u0432\u043e\u0434\u0438\u043b\u0430\u0441\u044c. \u0412\u0430\u0448\u0430 \u043a\u043e\u043d\u0444\u0438\u0433\u0443\u0440\u0430\u0446\u0438\u044f \u0441\u043e\u0445\u0440\u0430\u043d\u0435\u043d\u0430, \u0438 \u0432\u044b \u0441\u043c\u043e\u0436\u0435\u0442\u0435 \u043e\u0444\u043e\u0440\u043c\u0438\u0442\u044c \u0437\u0430\u043a\u0430\u0437 \u043f\u043e\u0441\u043b\u0435 \u0432\u043e\u0437\u043e\u0431\u043d\u043e\u0432\u043b\u0435\u043d\u0438\u044f \u043f\u0440\u043e\u0434\u0430\u0436.",
  "Got it": "\u041f\u043e\u043d\u044f\u0442\u043d\u043e",
  "Sales paused": "\u041f\u0440\u043e\u0434\u0430\u0436\u0438 \u043f\u0440\u0438\u043e\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d\u044b",
  "Sales resumed": "\u041f\u0440\u043e\u0434\u0430\u0436\u0438 \u0432\u043e\u0437\u043e\u0431\u043d\u043e\u0432\u043b\u0435\u043d\u044b",
  "Failed to update the sales switch": "\u041d\u0435 \u0443\u0434\u0430\u043b\u043e\u0441\u044c \u0438\u0437\u043c\u0435\u043d\u0438\u0442\u044c \u043f\u0435\u0440\u0435\u043a\u043b\u044e\u0447\u0430\u0442\u0435\u043b\u044c \u043f\u0440\u043e\u0434\u0430\u0436",
  "Sales are paused: every model shows the unavailable notice when a customer tries to pay": "\u041f\u0440\u043e\u0434\u0430\u0436\u0438 \u043f\u0440\u0438\u043e\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d\u044b: \u043f\u0440\u0438 \u043f\u043e\u043f\u044b\u0442\u043a\u0435 \u043e\u043f\u043b\u0430\u0442\u044b \u0432\u0441\u0435 \u043c\u043e\u0434\u0435\u043b\u0438 \u043f\u043e\u043a\u0430\u0437\u044b\u0432\u0430\u044e\u0442 \u0443\u0432\u0435\u0434\u043e\u043c\u043b\u0435\u043d\u0438\u0435 \u043e \u043d\u0435\u0434\u043e\u0441\u0442\u0443\u043f\u043d\u043e\u0441\u0442\u0438",
  "Sales are open: customers can place orders normally": "\u041f\u0440\u043e\u0434\u0430\u0436\u0438 \u043e\u0442\u043a\u0440\u044b\u0442\u044b: \u043a\u043b\u0438\u0435\u043d\u0442\u044b \u043c\u043e\u0433\u0443\u0442 \u043e\u0444\u043e\u0440\u043c\u043b\u044f\u0442\u044c \u0437\u0430\u043a\u0430\u0437\u044b \u043a\u0430\u043a \u043e\u0431\u044b\u0447\u043d\u043e",
  "Resume sales": "\u0412\u043e\u0437\u043e\u0431\u043d\u043e\u0432\u0438\u0442\u044c \u043f\u0440\u043e\u0434\u0430\u0436\u0438",
  "Pause sales": "\u041f\u0440\u0438\u043e\u0441\u0442\u0430\u043d\u043e\u0432\u0438\u0442\u044c \u043f\u0440\u043e\u0434\u0430\u0436\u0438",
 },
 "vi": {
  "This server model is not available right now": "M\u1eabu m\u00e1y ch\u1ee7 n\u00e0y hi\u1ec7n kh\u00f4ng kh\u1ea3 d\u1ee5ng",
  "No server model can be ordered at the moment": "Hi\u1ec7n kh\u00f4ng th\u1ec3 \u0111\u1eb7t mua b\u1ea5t k\u1ef3 m\u1eabu m\u00e1y ch\u1ee7 n\u00e0o",
  "Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.": "M\u00e1y \u0111\u01b0\u1ee3c chu\u1ea9n b\u1ecb th\u1ee7 c\u00f4ng n\u00ean vi\u1ec7c b\u00e1n t\u1ea1m d\u1eebng cho \u0111\u1ebfn khi l\u00f4 ti\u1ebfp theo s\u1eb5n s\u00e0ng. Vui l\u00f2ng li\u00ean h\u1ec7 qu\u1ea3n tr\u1ecb vi\u00ean \u0111\u1ec3 bi\u1ebft khi n\u00e0o m\u1eabu b\u1ea1n mu\u1ed1n c\u00f3 th\u1ec3 b\u00e0n giao.",
  "Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.": "Ch\u01b0a b\u1ecb tr\u1eeb b\u1ea5t k\u1ef3 kho\u1ea3n ph\u00ed n\u00e0o. C\u1ea5u h\u00ecnh c\u1ee7a b\u1ea1n \u0111\u01b0\u1ee3c gi\u1eef l\u1ea1i v\u00e0 b\u1ea1n c\u00f3 th\u1ec3 \u0111\u1eb7t h\u00e0ng khi vi\u1ec7c b\u00e1n \u0111\u01b0\u1ee3c m\u1edf l\u1ea1i.",
  "Got it": "\u0110\u00e3 hi\u1ec3u",
  "Sales paused": "\u0110\u00e3 t\u1ea1m d\u1eebng b\u00e1n",
  "Sales resumed": "\u0110\u00e3 m\u1edf l\u1ea1i b\u00e1n",
  "Failed to update the sales switch": "C\u1eadp nh\u1eadt c\u00f4ng t\u1eafc b\u00e1n h\u00e0ng th\u1ea5t b\u1ea1i",
  "Sales are paused: every model shows the unavailable notice when a customer tries to pay": "\u0110ang t\u1ea1m d\u1eebng b\u00e1n: m\u1ecdi m\u1eabu \u0111\u1ec1u hi\u1ec3n th\u1ecb th\u00f4ng b\u00e1o kh\u00f4ng kh\u1ea3 d\u1ee5ng khi kh\u00e1ch nh\u1ea5n thanh to\u00e1n",
  "Sales are open: customers can place orders normally": "\u0110ang m\u1edf b\u00e1n: kh\u00e1ch c\u00f3 th\u1ec3 \u0111\u1eb7t h\u00e0ng b\u00ecnh th\u01b0\u1eddng",
  "Resume sales": "M\u1edf l\u1ea1i b\u00e1n",
  "Pause sales": "T\u1ea1m d\u1eebng b\u00e1n",
 },
}

for loc, entries in ENTRIES.items():
    p = 'web/default/src/i18n/locales/%s.json' % loc
    raw = open(p, encoding='utf-8').read()
    idx = raw.rfind('\n  }\n}')
    assert idx > 0, loc
    head, tail = raw[:idx], raw[idx:]
    existing = json.loads(raw)['translation']
    new = {k: v for k, v in entries.items() if k not in existing}
    if not new:
        print(loc, 'already present')
        continue
    lines = ',\n'.join(
        '    ' + json.dumps(k, ensure_ascii=False) + ': ' + json.dumps(v, ensure_ascii=False)
        for k, v in new.items()
    )
    raw2 = head + ',\n' + lines + tail
    parsed = json.loads(raw2)['translation']
    for k, v in new.items():
        assert parsed[k] == v, (loc, k)
    open(p, 'w', encoding='utf-8', newline='\n').write(raw2)
    print(loc, 'inserted', len(new))
