package app.moneyball.sms.parser

/** The body of `POST /api/v1/integrations/drafts`, written by hand so this module needs no JSON library. */
object DraftJson {
    fun body(d: DraftCandidate, source: String): String {
        val f = linkedMapOf<String, String>() // name -> already-encoded JSON value
        f["date"] = quote(d.date.toString())
        f["amount"] = d.amount.toPlainString()
        f["description"] = quote(d.description)
        d.category?.let { f["category"] = quote(it) }
        d.subcategory?.let { f["subcategory"] = quote(it) }
        d.methodName?.let { f["paymentMethod"] = quote(it) }
        d.methodType?.let { f["paymentMethodType"] = quote(it.name) }
        d.methodLast4?.let { f["paymentMethodLast4"] = quote(it) }
        f["source"] = quote(source)
        f["externalId"] = quote(d.externalId)
        return f.entries.joinToString(",", "{", "}") { (k, v) -> "${quote(k)}:$v" }
    }

    fun quote(s: String): String = buildString(s.length + 2) {
        append('"')
        for (c in s) when {
            c == '"' -> append("\\\"")
            c == '\\' -> append("\\\\")
            c == '\n' -> append("\\n")
            c == '\r' -> append("\\r")
            c == '\t' -> append("\\t")
            c < ' ' -> append("\\u%04x".format(c.code))
            else -> append(c)
        }
        append('"')
    }
}
