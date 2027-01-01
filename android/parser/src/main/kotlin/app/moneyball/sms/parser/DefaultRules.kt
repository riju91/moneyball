package app.moneyball.sms.parser

/**
 * Starting rules, written against the category names in the project's own category sheet.
 * They are only a starting point: the app lets the person edit them. A merchant that fits
 * more than one category (Amazon, Flipkart) is deliberately left out, so the draft arrives
 * without a category and the reviewer chooses, rather than being filed under a wrong one.
 * Order matters: the first rule that matches wins, so specific rules come before general ones.
 */
object DefaultRules {
    private fun r(category: String, sub: String?, vararg keywords: String, merchant: String? = null, anywhere: Boolean = false) =
        CategoryRule(keywords.toList(), category, sub, merchant, anywhere)

    val debit: List<CategoryRule> = listOf(
        // groceries before dining, so "Swiggy Instamart" is groceries and plain "Swiggy" is food
        r("Daily supplies", "Groceries", "swiggy instamart", "instamart", merchant = "Swiggy Instamart"),
        r("Daily supplies", "Groceries", "blinkit", merchant = "Blinkit"),
        r("Daily supplies", "Groceries", "zepto", merchant = "Zepto"),
        r("Daily supplies", "Groceries", "bigbasket", "big basket", merchant = "BigBasket"),
        r("Daily supplies", "Groceries", "dmart", "d mart", "avenue supermarts", merchant = "DMart"),
        r("Daily supplies", "Groceries", "jiomart", "jio mart", "reliance fresh", "reliance smart", "more retail", "nature's basket",
            "spencer", "licious", "freshtohome", "milkbasket", "country delight", "supermarket", "kirana", "grocer"),
        r("Dining", "Order-in", "swiggy", merchant = "Swiggy"),
        r("Dining", "Order-in", "zomato", merchant = "Zomato"),
        r("Dining", "Order-in", "eatsure", "box8", "faasos", "behrouz", "ovenstory"),
        r("Dining", "Restaurants", "restaurant", "cafe", "café", "starbucks", "mcdonald", "mcdonalds", "kfc", "domino", "dominos",
            "pizza hut", "burger king", "subway", "barbeque nation", "haldiram", "chaayos", "third wave", "blue tokai", "bistro",
            "eatery", "dhaba", "biryani", "bakery", "dining"),
        r("Transport", "Cabs", "uber", merchant = "Uber"),
        r("Transport", "Cabs", "ola", "olacabs", "ola cabs", merchant = "Ola"),
        r("Transport", "Cabs", "rapido", "blusmart", "meru", "indrive", "namma yatri"),
        r("Transport", "Tolls", "fastag", "toll", "nhai", "netc"),
        r("Transport", "Parking", "parking"),
        r("Transport", "Fuel", "petrol", "diesel", "hpcl", "bpcl", "iocl", "indian oil", "bharat petroleum", "hindustan petroleum",
            "shell", "nayara", "reliance bp", "jio-bp", "jio bp", "fuel"),
        r("Transport", "Public transport", "metro", "dmrc", "bmrcl", "bmtc", "nmmt", "best bus"),
        r("Travel", "Transport", "irctc", "redbus", "abhibus", "indian railways", "railway", merchant = null),
        r("Travel", "Flights", "indigo", "goindigo", "air india", "akasa", "spicejet", "vistara", "air asia", "airasia", "airline", "flight"),
        r("Travel", "Hotels", "oyo", "airbnb", "booking.com", "agoda", "marriott", "hyatt", "treebo", "fabhotels", "taj hotels", "hotel", "resort"),
        r("Travel", null, "makemytrip", "make my trip", "goibibo", "cleartrip", "yatra", "ixigo", "easemytrip"),
        r("Subscriptions", "Netflix", "netflix", merchant = "Netflix"),
        r("Subscriptions", "Spotify", "spotify", merchant = "Spotify"),
        r("Subscriptions", "Prime", "prime video", "amazon prime", "primevideo", merchant = "Amazon Prime"),
        r("Subscriptions", "Hotstar", "hotstar", "disney", merchant = "Hotstar"),
        r("Subscriptions", "Youtube", "youtube", "youtube premium", merchant = "YouTube"),
        r("Subscriptions", "Google One", "google one", "googleone", merchant = "Google One"),
        r("Subscriptions", "Apple TV", "apple tv", "appletv"),
        r("Subscriptions", "Claude", "anthropic", "claude.ai"),
        r("Subscriptions", null, "jiocinema", "sonyliv", "zee5", "audible", "apple.com/bill", "icloud"),
        r("Utilities", "Electricity", "bescom", "electricity", "tata power", "adani electricity", "msedcl", "mseb", "bses", "tneb",
            "tangedco", "cesc", "torrent power", "kseb", "power bill"),
        r("Utilities", "Gas", "indane", "hp gas", "bharatgas", "bharat gas", "mahanagar gas", "indraprastha gas", "adani gas", "lpg", "piped gas", "png"),
        r("Utilities", "Wifi", "act fibernet", "act broadband", "xstream", "hathway", "you broadband", "tikona", "excitel", "broadband", "fibernet", "wifi"),
        r("Utilities", "Mobile", "airtel", "jio", "vodafone", "bsnl", "mobile recharge", "recharge", "postpaid", merchant = null),
        r("Health", "Medicines", "apollo pharmacy", "pharmeasy", "1mg", "netmeds", "medplus", "pharmacy", "chemist", "medical store", "medicine"),
        r("Health", "Diagnostics", "lal path", "thyrocare", "metropolis", "pathology", "diagnostic", "redcliffe"),
        r("Health", "Insurance", "star health", "care health", "niva bupa", "hdfc ergo", "health insurance"),
        r("Health", "Doctor", "hospital", "clinic", "practo", "doctor", "consultation"),
        r("Finance costs", "Credit card fees", "annual fee", "joining fee", "late payment fee", "finance charge", "interest charge", anywhere = true),
        r("Finance costs", "Banking charges", "sms charges", "service charge", "amc charges", "min bal charges", "debit card annual", anywhere = true),
        r("Finance costs", "Taxes", "income tax", "advance tax", "tds"),
        r("Finance costs", "Life insurance", "lic of india", "lic premium", "hdfc life", "sbi life", "icici prudential", "max life", "tata aia"),
        r("Entertainment", "Movies", "bookmyshow", "book my show", "pvr", "inox", "cinepolis", "cinema", "movie", merchant = null),
        r("Bad habits", "Alcohol", "wine", "liquor", "beer", "brewery", "spirits", "pub"),
        r("Personal care", "Cosmetics", "nykaa", "sephora", "purplle", "cosmetic"),
        r("Personal care", "Apparel", "myntra", "ajio", "zara", "h&m", "uniqlo", "lifestyle", "pantaloons", "westside", "max fashion",
            "tata cliq", "decathlon", "levi", "nike", "adidas", "puma"),
        r("Personal care", "Salon", "salon", "jawed habib", "barber", "spa"),
        r("Personal care", "Electronics", "croma", "reliance digital", "vijay sales", "apple store", "imagine", "samsung", "oneplus"),
        r("Hobbies", "Books", "kindle", "crossword", "bookstore", "book store"),
        r("Hobbies", "Courses", "udemy", "coursera", "upgrad", "unacademy", "byju", "skillshare", "masterclass"),
        r("Giving", "Donations", "donation", "ngo", "relief fund", "pm cares", "giveindia", "give india", "ketto", "milaap"),
        r("Giving", "Gifts", "archies", "ferns n petals", "fnp"),
        r("House", "Furniture, furnishings, equipments", "ikea", "pepperfry", "urban ladder", "hometown", "godrej interio", "furniture"),
        r("House", "Maintenance", "society maintenance", "apartment maintenance", "maintenance charges", anywhere = true),
        r("House", "Repairs", "plumber", "electrician", "repair"),
        r("House", null, "urban company", "urbanclap"),
    )

    val credit: List<CategoryRule> = listOf(
        r("Salary", "Meal Voucher", "meal voucher", "sodexo", "pluxee", anywhere = true),
        r("Salary", "Reimbursement", "reimbursement", "reimb", anywhere = true),
        r("Salary", "Salary", "salary", "sal cr", anywhere = true),
        r("Others", "Interest", "interest", "int.pd", "int pd", "int. pd", anywhere = true),
        r("Others", "Cashback", "cashback", "cash back", anywhere = true),
    )
}
