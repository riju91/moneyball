package app.moneyball.sms

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.text.format.DateUtils
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.moneyball.sms.parser.RulesText
import app.moneyball.sms.parser.Senders
import app.moneyball.sms.parser.ServerUrl
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private val Purple = Color(0xFF5B3DF5)
private val Green = Color(0xFF12A594)
private val Amber = Color(0xFFB7791F)
private val Red = Color(0xFFE5484D)
private val Grey = Color(0xFF6B6880)

private fun hasSmsAccess(c: Context) =
    c.checkSelfPermission(Manifest.permission.RECEIVE_SMS) == PackageManager.PERMISSION_GRANTED &&
        c.checkSelfPermission(Manifest.permission.READ_SMS) == PackageManager.PERMISSION_GRANTED

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Page(title: String, onBack: (() -> Unit)?, actions: @Composable () -> Unit = {}, content: @Composable () -> Unit) {
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(title, fontWeight = FontWeight.SemiBold) },
                navigationIcon = { if (onBack != null) TextButton(onClick = onBack) { Text("Back", color = Color.White) } },
                actions = { actions() },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = Purple, titleContentColor = Color.White, actionIconContentColor = Color.White),
            )
        },
    ) { pad -> Column(Modifier.padding(pad).fillMaxSize()) { content() } }
}

private val cardColors @Composable get() = CardDefaults.cardColors(containerColor = Color.White)

@Composable
private fun Banner(text: String, color: Color, action: String? = null, onAction: () -> Unit = {}) {
    Card(colors = CardDefaults.cardColors(containerColor = color.copy(alpha = 0.12f)), modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp)) {
            Text(text, color = Color(0xFF2A2740), fontSize = 14.sp)
            if (action != null) TextButton(onClick = onAction) { Text(action, color = color, fontWeight = FontWeight.SemiBold) }
        }
    }
}

@Composable
private fun Count(label: String, n: Int, color: Color, modifier: Modifier = Modifier) {
    Column(modifier, horizontalAlignment = androidx.compose.ui.Alignment.CenterHorizontally) {
        Text(n.toString(), fontSize = 24.sp, fontWeight = FontWeight.Bold, color = color)
        Text(label, fontSize = 12.sp, color = Grey)
    }
}

// ---------------------------------------------------------------- home

@Composable
fun HomeScreen(reloadKey: Int, onOpen: (Screen) -> Unit, onChanged: () -> Unit) {
    val ctx = LocalContext.current
    val prefs = Prefs.get(ctx)
    val db = Db.get(ctx)
    // the queue changes in the background (new texts, the sender finishing), so look again every couple of seconds
    var poll by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) { while (true) { delay(2000); poll++ } }
    val counts = remember(reloadKey, poll) { db.counts() }
    val rows = remember(reloadKey, poll) { db.recent(60) }
    val smsOk = remember(reloadKey) { hasSmsAccess(ctx) }
    val scope = rememberCoroutineScope()
    var note by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }

    val askPermissions = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { onChanged() }
    fun permissionList(): Array<String> = buildList {
        add(Manifest.permission.RECEIVE_SMS); add(Manifest.permission.READ_SMS)
        if (Build.VERSION.SDK_INT >= 33) add(Manifest.permission.POST_NOTIFICATIONS)
    }.toTypedArray()

    fun scan(days: Int) {
        busy = true; note = "Reading the last $days days of messages…"
        scope.launch {
            val r = withContext(Dispatchers.IO) { InboxScanner.scan(ctx, days) }
            busy = false
            note = "Read ${r.read} messages: ${r.drafts} new drafts, ${r.skipped} skipped" + if (r.alreadySeen > 0) ", ${r.alreadySeen} seen before." else "."
            onChanged()
        }
    }

    Page("Moneyball SMS", onBack = null, actions = { TextButton(onClick = { onOpen(Screen.SETTINGS) }) { Text("Settings", color = Color.White) } }) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (!prefs.configured) item { Banner("Enter your Moneyball server address and an API key to start sending drafts.", Purple, "Set up", { onOpen(Screen.SETUP) }) }
            prefs.pausedReason?.let { reason -> item { Banner(reason, Red, "Open setup", { onOpen(Screen.SETUP) }) } }
            if (!smsOk) item {
                Banner(
                    "To read bank texts the app needs permission to receive and read SMS. " +
                        "Only bank-style senders are read, and only the amount, date, merchant and a guess at the category leave the phone. " +
                        "If Android says the setting is restricted, open the app's info page, tap the ⋮ menu and choose \"Allow restricted settings\", then try again.",
                    Amber, "Allow SMS access", { askPermissions.launch(permissionList()) },
                )
            }
            item {
                Card(Modifier.fillMaxWidth(), colors = cardColors) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Text(if (prefs.baseUrl.isBlank()) "No server yet" else prefs.baseUrl, fontWeight = FontWeight.SemiBold)
                        Text(
                            if (poll < 0 || prefs.lastSyncMillis == 0L) "Nothing sent yet"
                            else "Last draft sent " + DateUtils.getRelativeTimeSpanString(prefs.lastSyncMillis, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS),
                            color = Grey, fontSize = 13.sp,
                        )
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                            Count("Sent", counts[Status.SENT] ?: 0, Green, Modifier)
                            Count("Waiting", counts[Status.QUEUED] ?: 0, Amber, Modifier)
                            Count("Failed", counts[Status.FAILED] ?: 0, Red, Modifier)
                            Count("Skipped", counts[Status.IGNORED] ?: 0, Grey, Modifier)
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = { db.makeDueNow(); SendWorker.schedule(ctx); note = "Sending what is waiting…"; onChanged() }, enabled = prefs.configured && prefs.pausedReason == null) { Text("Send now") }
                            if ((counts[Status.FAILED] ?: 0) > 0) OutlinedButton(onClick = { db.requeueFailed(); SendWorker.schedule(ctx); onChanged() }) { Text("Retry failed") }
                        }
                        note?.let { Text(it, fontSize = 13.sp, color = Purple) }
                    }
                }
            }
            item {
                Card(Modifier.fillMaxWidth(), colors = cardColors) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text("Look through messages already on the phone", fontWeight = FontWeight.SemiBold)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            OutlinedButton(onClick = { scan(30) }, enabled = smsOk && !busy) { Text("Last 30 days") }
                            OutlinedButton(onClick = { scan(90) }, enabled = smsOk && !busy) { Text("Last 90 days") }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            TextButton(onClick = { onOpen(Screen.SETUP) }) { Text("Server & key") }
                            TextButton(onClick = { onOpen(Screen.RULES) }) { Text("Category rules") }
                        }
                    }
                }
            }
            if (rows.isEmpty()) item { Text("Nothing here yet. New bank texts show up as they arrive.", color = Grey) }
            items(rows, key = { it.id }) { row -> RowCard(row, onChanged) }
        }
    }
}

@Composable
private fun RowCard(row: Row, onChanged: () -> Unit) {
    val ctx = LocalContext.current
    val (label, color) = when (row.status) {
        Status.SENT -> "Sent" to Green
        Status.QUEUED -> "Waiting" to Amber
        Status.FAILED -> "Failed" to Red
        Status.IGNORED -> "Skipped" to Grey
    }
    Card(Modifier.fillMaxWidth(), colors = cardColors) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text(label, color = color, fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
                Text(DateUtils.getRelativeTimeSpanString(row.receivedAt, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString(), color = Grey, fontSize = 12.sp)
            }
            if (row.status == Status.IGNORED) {
                Text("${row.sender}: ${row.reason ?: "skipped"}", fontSize = 14.sp)
            } else {
                Text(row.summary, fontSize = 15.sp)
                if (!row.message.isNullOrBlank()) Text(row.message, color = Grey, fontSize = 12.sp)
            }
            Row {
                if (row.status == Status.QUEUED || row.status == Status.FAILED) TextButton(onClick = { Db.get(ctx).delete(row.id); onChanged() }) { Text("Don't send") }
                if (row.status == Status.IGNORED) TextButton(onClick = { Prefs.get(ctx).addBlockedSender(row.sender); Db.get(ctx).delete(row.id); onChanged() }) { Text("Ignore ${row.sender} from now on") }
            }
        }
    }
}

// ---------------------------------------------------------------- setup

@Composable
fun SetupScreen(onBack: () -> Unit, onChanged: () -> Unit) {
    val ctx = LocalContext.current
    val prefs = Prefs.get(ctx)
    val scope = rememberCoroutineScope()
    var url by remember { mutableStateOf(prefs.baseUrl) }
    var key by remember { mutableStateOf(prefs.apiKey) }
    var source by remember { mutableStateOf(prefs.source) }
    var message by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }

    fun checkedUrl(): String? {
        val c = ServerUrl.normalize(url, allowLocalHttp = BuildConfig.DEBUG)
        if (c.url == null) message = c.problem
        return c.url
    }

    Page("Server & key", onBack) {
        Column(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("Ask a Moneyball administrator to create an API key on the API keys page, and paste it here. The key can only add drafts to one account.", color = Grey, fontSize = 14.sp)
            OutlinedTextField(url, { url = it }, label = { Text("Server address") }, placeholder = { Text("https://your-app.onrender.com") }, singleLine = true, modifier = Modifier.fillMaxWidth(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
            OutlinedTextField(key, { key = it.trim() }, label = { Text("API key") }, placeholder = { Text("mb_…") }, singleLine = true, visualTransformation = PasswordVisualTransformation(), modifier = Modifier.fillMaxWidth())
            OutlinedTextField(source, { source = it }, label = { Text("Label shown on each draft") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            if (key.isNotEmpty() && !key.startsWith("mb_")) Text("Moneyball keys start with mb_ — check you copied the whole key.", color = Amber, fontSize = 13.sp)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(enabled = !busy, onClick = {
                    val clean = checkedUrl() ?: return@Button
                    // the lists belong to one account: another server or key means another list
                    if (clean != prefs.baseUrl || key != prefs.apiKey) prefs.clearCatalog()
                    prefs.baseUrl = clean; prefs.apiKey = key; prefs.source = source; prefs.pausedReason = null
                    Db.get(ctx).makeDueNow(); SendWorker.schedule(ctx)
                    url = clean; message = "Saved. Loading your categories…"; onChanged()
                    busy = true
                    scope.launch {
                        val o = withContext(Dispatchers.IO) { CatalogSync.refresh(ctx) }
                        message = "Saved. " + (if (o.ok) "Loaded " else "") + o.message
                        busy = false; onChanged()
                    }
                }) { Text("Save") }
                OutlinedButton(enabled = !busy && key.isNotBlank(), onClick = {
                    val clean = checkedUrl() ?: return@OutlinedButton
                    busy = true; message = "Connecting… a sleeping server can take a minute."
                    scope.launch { message = withContext(Dispatchers.IO) { Sender.testConnection(clean, key) }; busy = false }
                }) { Text("Test connection") }
            }
            message?.let { Text(it, color = Purple, fontSize = 14.sp) }
        }
    }
}

// ---------------------------------------------------------------- rules

@Composable
fun RulesScreen(onBack: () -> Unit) {
    val ctx = LocalContext.current
    val prefs = Prefs.get(ctx)
    var debit by remember { mutableStateOf(prefs.debitRulesText) }
    var credit by remember { mutableStateOf(prefs.creditRulesText) }
    var message by remember { mutableStateOf<String?>(null) }

    Page("Category rules", onBack) {
        Column(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                "One rule per line:  words, words > Category > Subcategory > Name to show.\n" +
                    "Subcategory and name are optional. Start a line with * to look for the words anywhere in the message. " +
                    "Use your own category names. A name Moneyball does not know still arrives, as a hint you can fix when reviewing.",
                color = Grey, fontSize = 13.sp,
            )
            OutlinedTextField(debit, { debit = it }, label = { Text("Payments") }, minLines = 8, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(credit, { credit = it }, label = { Text("Money received (only used when switched on in Settings)") }, minLines = 4, modifier = Modifier.fillMaxWidth())
            prefs.catalog()?.let { cat ->
                val unknown = (RulesText.parse(debit).rules + RulesText.parse(credit).rules).map { it.category }.distinct().filter { !cat.hasCategory(it) }
                if (unknown.isNotEmpty()) Text(
                    "Not among your Moneyball categories: ${unknown.joinToString(", ")}. These still arrive, as hints to fix when reviewing, " +
                        "unless their subcategory is found in exactly one of your categories.",
                    color = Amber, fontSize = 13.sp,
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(onClick = {
                    val d = RulesText.parse(debit); val c = RulesText.parse(credit)
                    val problems = d.problems + c.problems
                    if (problems.isNotEmpty()) message = problems.joinToString("\n")
                    else { prefs.debitRulesText = debit; prefs.creditRulesText = credit; message = "Saved ${d.rules.size + c.rules.size} rules." }
                }) { Text("Save") }
                OutlinedButton(onClick = { prefs.resetRules(); debit = prefs.debitRulesText; credit = prefs.creditRulesText; message = "Back to the starting rules." }) { Text("Reset") }
            }
            message?.let { Text(it, color = Purple, fontSize = 14.sp) }
        }
    }
}

// ---------------------------------------------------------------- settings

@Composable
fun SettingsScreen(onBack: () -> Unit, onChanged: () -> Unit) {
    val ctx = LocalContext.current
    val prefs = Prefs.get(ctx)
    var credits by remember { mutableStateOf(prefs.includeCredits) }
    var atm by remember { mutableStateOf(prefs.includeAtm) }
    var allowed by remember { mutableStateOf(prefs.allowedSenders.joinToString(", ")) }
    var blocked by remember { mutableStateOf(prefs.blockedSenders.joinToString(", ")) }
    var message by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    var listNote by remember { mutableStateOf<String?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    var listsAt by remember { mutableStateOf(prefs.catalogAt) }

    fun split(s: String) = s.split(",", "\n").map { Senders.normalize(it) }.filter { it.isNotEmpty() }.toSet()

    Page("Settings", onBack) {
        Column(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Card(colors = CardDefaults.cardColors(containerColor = Color.White), modifier = Modifier.fillMaxWidth()) {
                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("Your categories and payment methods", fontWeight = FontWeight.SemiBold)
                    val cat = prefs.catalog()
                    Text(
                        if (cat == null) "Not loaded. Guesses use your rules alone, and the server decides what matches."
                        else CatalogSync.summary(cat) + " Loaded " + DateUtils.getRelativeTimeSpanString(listsAt, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS) + ".",
                        color = Grey, fontSize = 13.sp,
                    )
                    Text("With them, a guess is written in your own category names and a card is matched to yours. They are kept encrypted on this phone and never sent anywhere.", color = Grey, fontSize = 12.sp)
                    OutlinedButton(enabled = prefs.configured && !refreshing, onClick = {
                        refreshing = true; listNote = "Loading…"
                        scope.launch {
                            val o = withContext(Dispatchers.IO) { CatalogSync.refresh(ctx) }
                            listNote = (if (o.ok) "Loaded " else "") + o.message; listsAt = prefs.catalogAt; refreshing = false
                        }
                    }) { Text("Refresh now") }
                    listNote?.let { Text(it, color = Purple, fontSize = 13.sp) }
                }
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                Column(Modifier.weight(1f).padding(end = 12.dp)) { Text("Include money received", fontWeight = FontWeight.SemiBold); Text("Salary, refunds, interest and cashback", color = Grey, fontSize = 13.sp) }
                Switch(credits, { credits = it; prefs.includeCredits = it })
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                Column(Modifier.weight(1f).padding(end = 12.dp)) { Text("Include ATM withdrawals", fontWeight = FontWeight.SemiBold); Text("Off by default: the spending itself is the real expense", color = Grey, fontSize = 13.sp) }
                Switch(atm, { atm = it; prefs.includeAtm = it })
            }
            OutlinedTextField(allowed, { allowed = it }, label = { Text("Also read these senders") }, supportingText = { Text("Comma separated. Only needed for senders that are not bank-style names, such as a phone number.") }, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(blocked, { blocked = it }, label = { Text("Never read these senders") }, supportingText = { Text("Comma separated, for example HDFCBK") }, modifier = Modifier.fillMaxWidth())
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(onClick = { prefs.allowedSenders = split(allowed); prefs.blockedSenders = split(blocked); message = "Saved."; onChanged() }) { Text("Save senders") }
                OutlinedButton(onClick = { Db.get(ctx).clearAll(); message = "History cleared. Drafts already sent stay in Moneyball."; onChanged() }) { Text("Clear history") }
            }
            message?.let { Text(it, color = Purple, fontSize = 14.sp) }
            Spacer(Modifier.height(8.dp))
            Text(
                "What leaves this phone: for each expense text, the amount, date, a short description (usually the merchant), " +
                    "a guessed category, and the payment method with the last four card digits if the text had them. " +
                    "The message text, your other messages and your contacts never do. The API key is kept in encrypted storage.",
                color = Grey, fontSize = 12.sp,
            )
        }
    }
}
