package cloud.aether.nas

import android.Manifest
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.widget.MediaController
import android.widget.VideoView
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.IntentCompat
import coil.compose.AsyncImage
import coil.request.ImageRequest
import kotlinx.coroutines.*
import org.json.JSONArray
import org.json.JSONObject

class MainActivity : ComponentActivity() {
    private var incoming by mutableStateOf<List<Uri>?>(null)

    private fun receiveShare(intent: Intent) {
        if (intent.action != Intent.ACTION_SEND && intent.action != Intent.ACTION_SEND_MULTIPLE)
            return
        incoming =
            buildList {
                    if (intent.action == Intent.ACTION_SEND) {
                        IntentCompat.getParcelableExtra(
                                intent,
                                Intent.EXTRA_STREAM,
                                Uri::class.java,
                            )
                            ?.let(::add)
                    } else {
                        IntentCompat.getParcelableArrayListExtra(
                                intent,
                                Intent.EXTRA_STREAM,
                                Uri::class.java,
                            )
                            ?.let(::addAll)
                    }
                    intent.clipData?.let { clip ->
                        for (i in 0 until clip.itemCount) clip.getItemAt(i).uri?.let(::add)
                    }
                }
                .distinct()
                .filter { it.scheme == "content" && it.authority != packageName + ".files" }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        receiveShare(intent)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putBoolean("sharePending", incoming != null)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        AppContext.instance = applicationContext
        enableEdgeToEdge()
        if (savedInstanceState == null || savedInstanceState.getBoolean("sharePending"))
            receiveShare(intent)
        setContent { AetherTheme { Dashboard(incoming) { incoming = null } } }
    }
}

@Composable
fun Dashboard(incoming: List<Uri>?, consumeShare: () -> Unit) {
    val c = LocalContext.current
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) { withContext(Dispatchers.IO) { Jobs.cleanInterruptedCopies(c) } }
    var cloud by remember { mutableStateOf(Cloud.from(c)) }
    var tab by rememberSaveable { mutableStateOf(if (!cloud.signedIn) "设置" else "概览") }
    var address by rememberSaveable { mutableStateOf(cloud.address) }
    var username by rememberSaveable { mutableStateOf(cloud.username) }
    var password by remember { mutableStateOf("") }
    var changingPassword by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }
    var tick by remember { mutableIntStateOf(0) }
    var overview by remember(cloud.address, cloud.signedIn) { mutableStateOf(JSONObject()) }
    var online by remember(cloud.address, cloud.signedIn) { mutableStateOf<Boolean?>(null) }
    var libraryTab by rememberSaveable { mutableStateOf("文件") }
    var transferTab by rememberSaveable { mutableStateOf("上传") }
    var tasks by remember(tab, cloud.address) { mutableStateOf(listOf<JSONObject>()) }
    var root by rememberSaveable(cloud.address) { mutableStateOf("") }
    val destinations = overview.optJSONArray("roots")?.objects().orEmpty()
    val writable = destinations.filter { it.text("dataRoot").isNotEmpty() }
    val browsing = destinations.find { it.text("id") == root || it.text("dataRoot") == root }
    val preferences = remember { c.getSharedPreferences("upload-target", 0) }
    var preferred by
        remember(cloud.address) {
            mutableStateOf(preferences.getString(cloud.address, "").orEmpty())
        }
    val defaultDrive = writable.find { it.text("dataRoot") == preferred } ?: writable.firstOrNull()
    val destination =
        if (tab == "文件") browsing?.takeIf { it.text("dataRoot").isNotEmpty() } else defaultDrive
    var pickerRoot by rememberSaveable { mutableStateOf("") }
    var parent by rememberSaveable(cloud.address) { mutableStateOf(".") }
    var search by rememberSaveable(tab) { mutableStateOf("") }
    var preview by remember { mutableStateOf<JSONObject?>(null) }
    var selected by remember(tab, root, parent, search) { mutableStateOf(setOf<String>()) }
    var files by
        remember(cloud.address, tab, root, parent, search) {
            mutableStateOf<List<JSONObject>?>(null)
        }
    var listError by
        remember(cloud.address, tab, root, parent, search) { mutableStateOf<String?>(null) }
    var pickerServer by rememberSaveable { mutableStateOf("") }
    var preparing by remember { mutableStateOf(false) }
    var connecting by remember { mutableStateOf(false) }
    fun go(page: String) {
        if (mainPage(page) == "文件") libraryTab = page
        if (mainPage(page) == "传输") transferTab = page
        tab = page
    }
    fun upDirectory() {
        if (parent != ".") parent = parent.substringBeforeLast('/', ".")
        else if (browsing != null && root != browsing.text("id")) {
            root = browsing.text("id")
            parent = "Aether"
        }
    }
    val canGoUp =
        tab == "文件" && (parent != "." || (browsing != null && root != browsing.text("id")))
    BackHandler(enabled = canGoUp || (tab != "概览" && cloud.signedIn)) {
        if (canGoUp) upDirectory() else if (tab == "AI 搜索") go("文件") else go("概览")
    }
    var confirming by remember { mutableStateOf<JSONObject?>(null) }
    var hits by remember { mutableStateOf(listOf<JSONObject>()) }
    var loading by remember { mutableStateOf(false) }
    var backup by remember {
        mutableStateOf(c.getSharedPreferences("backup", 0).getString("tree", null))
    }
    val host = remember { SnackbarHostState() }
    fun signedOut(next: Cloud) {
        cloud = next
        if (next.signedIn) return
        go("设置")
        preview = null
        confirming = null
        hits = emptyList()
        changingPassword = false
        password = ""
        message = "请使用用户名和密码登录"
    }
    LaunchedEffect(cloud, tick) {
        val connection = cloud
        if (!connection.signedIn) return@LaunchedEffect
        try {
            overview = withContext(Dispatchers.IO) { connection.obj("overview") }
            online = true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (e is ApiFailure && e.status == 401) {
                signedOut(connection.forgetSession(c))
                return@LaunchedEffect
            }
            online = false
            message = e.message ?: "读取托管目录失败"
        }
    }
    LaunchedEffect(cloud, overview) {
        if (overview.has("roots") && browsing == null) {
            root = destinations.firstOrNull()?.text("id").orEmpty()
            parent = "."
        }
    }
    LaunchedEffect(cloud) {
        val connection = cloud
        if (!connection.signedIn) return@LaunchedEffect
        while (isActive) {
            try {
                connection.fileChanges().collect { tick++ }
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiFailure) {
                if (e.status == 401) {
                    signedOut(connection.forgetSession(c))
                    return@LaunchedEffect
                }
            } catch (_: Exception) {}
            delay(2000)
        }
    }
    fun runTask(block: suspend () -> Unit) {
        scope.launch {
            try {
                block()
                tick++
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                message = e.message ?: "操作失败"
            }
        }
    }
    LaunchedEffect(message) {
        if (message.isNotEmpty()) {
            host.showSnackbar(message)
            message = ""
        }
    }
    LaunchedEffect(cloud, tab, tick, parent, root, search) {
        if (!cloud.signedIn) return@LaunchedEffect
        try {
            when (tab) {
                "文件",
                "照片",
                "视频" -> {
                    if (search.isNotBlank()) delay(140)
                    listError = null
                    if (tab == "文件" && root.isEmpty()) {
                        files = emptyList()
                        return@LaunchedEffect
                    }
                    val kind = if (tab == "照片") "images" else if (tab == "视频") "videos" else ""
                    val route =
                        Uri.Builder()
                            .apply {
                                if (kind.isNotEmpty()) appendQueryParameter("kind", kind)
                                else {
                                    appendQueryParameter("root", root)
                                    if (search.isEmpty() || !isArchive(root))
                                        appendQueryParameter("parent", parent)
                                }
                                if (search.isNotBlank()) appendQueryParameter("q", search)
                                appendQueryParameter("limit", "120")
                            }
                            .build()
                            .encodedQuery
                    files =
                        withContext(Dispatchers.IO) {
                            val all = mutableListOf<JSONObject>()
                            var offset = 0
                            do {
                                val result = cloud.obj("files?$route&offset=$offset")
                                val batch = result.getJSONArray("files").objects()
                                all += batch
                                offset += batch.size
                            } while (batch.isNotEmpty() && offset < result.getInt("total"))
                            all
                        }
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            listError = e.message ?: "读取文件失败"
        }
    }
    LaunchedEffect(tab, tick, cloud.address) {
        if (tab == "上传" || tab == "下载")
            while (isActive) {
                tasks =
                    Jobs.list(c).filter {
                        it.text("address") == cloud.address &&
                            it.text("direction") == if (tab == "上传") "upload" else "download"
                    }
                delay(750)
            }
    }
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    val notices = remember { c.getSharedPreferences("notifications", 0) }
    fun notifications() {
        if (
            Build.VERSION.SDK_INT >= 33 &&
                c.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                    PackageManager.PERMISSION_GRANTED
        )
            if (!notices.getBoolean("asked", false)) {
                notices.edit().putBoolean("asked", true).apply()
                permission.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
    }
    fun enqueue(uris: List<Uri>) {
        if (uris.isEmpty()) return
        val archive = pickerRoot
        if (archive.isEmpty() || pickerServer != cloud.address) {
            message = "上传目标已更改，请重新选择文件"
            return
        }
        preparing = true
        go("上传")
        runTask {
            try {
                val errors =
                    withContext(Dispatchers.IO) {
                        uris.distinct().mapNotNull { uri ->
                            try {
                                Jobs.upload(c, uri, archive, fromPicker = true)
                                null
                            } catch (e: CancellationException) {
                                throw e
                            } catch (e: Exception) {
                                e.message ?: "无法读取所选文件"
                            }
                        }
                    }
                if (errors.isNotEmpty()) message = "${errors.size} 项未能加入上传：" + errors.first()
                notifications()
            } finally {
                preparing = false
            }
        }
    }

    val pickFiles =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) {
            enqueue(it)
        }
    val pickPhotos =
        rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia()) {
            enqueue(it)
        }
    fun launchUpload(album: Boolean) {
        val drive = destination ?: return
        pickerRoot = drive.text("dataRoot")
        pickerServer = cloud.address
        if (album)
            pickPhotos.launch(
                PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)
            )
        else pickFiles.launch(arrayOf("*/*"))
    }
    val backupPicker =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
            if (uri != null && pickerServer == cloud.address) {
                runTask {
                    c.contentResolver.takePersistableUriPermission(
                        uri,
                        Intent.FLAG_GRANT_READ_URI_PERMISSION,
                    )
                    PhotoBackup.configure(c, uri, pickerRoot)
                    backup = uri.toString()
                    notifications()
                }
            }
        }
    fun requestDownload(items: List<JSONObject>) {
        if (items.isEmpty()) return
        runTask {
            withContext(Dispatchers.IO) { items.forEach { Jobs.download(c, it) } }
            selected = emptySet()
            go("下载")
            notifications()
        }
    }
    fun searchAI(id: String? = null) {
        runTask {
            loading = true
            try {
                hits =
                    withContext(Dispatchers.IO) {
                        JSONArray(
                                cloud.raw(
                                    "ai/search",
                                    "POST",
                                    if (id == null) JSONObject().put("query", search)
                                    else JSONObject().put("fileId", id),
                                )
                            )
                            .objects()
                    }
                go("AI 搜索")
            } finally {
                loading = false
            }
        }
    }
    fun chooseTarget(drive: JSONObject) {
        preferred = drive.text("dataRoot")
        preferences.edit().putString(cloud.address, preferred).apply()
    }
    val uploadEnabled = destination != null && !preparing
    LaunchedEffect(incoming, cloud.address) {
        if (incoming == null) return@LaunchedEffect
        preview = null
        confirming = null
        if (incoming.isEmpty()) {
            message = "此分享未包含文件，请从相册或文件管理中选择要上传的项目"
            consumeShare()
        } else if (!cloud.signedIn) {
            go("设置")
            message = "连接服务器后即可上传所选的 ${incoming.size} 项"
        }
    }
    val config = LocalConfiguration.current
    val sideNav = config.screenWidthDp >= 600 && config.screenWidthDp > config.screenHeightDp
    fun choosePage(page: String) {
        go(
            when (page) {
                "文件" -> libraryTab
                "传输" -> transferTab
                else -> page
            }
        )
    }
    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets =
            if (sideNav) WindowInsets.safeDrawing
            else
                WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal),
        snackbarHost = { SnackbarHost(host) },
        bottomBar = { if (!sideNav) MainNavigation(tab, choose = ::choosePage) },
    ) { pad ->
        ContentFrame(
            Modifier.fillMaxSize().padding(pad).consumeWindowInsets(pad).imePadding(),
            sideNav,
            tab,
            ::choosePage,
        ) {
            Column(Modifier.widthIn(max = 680.dp).fillMaxSize().padding(horizontal = 18.dp)) {
                if (!sideNav)
                    BrandHeader(
                        when {
                            !cloud.signedIn -> "未连接"
                            online == true -> "已连接"
                            online == false -> "连接失败"
                            else -> "连接中"
                        }
                    ) {
                        go("设置")
                    }
                key(tab) {
                    val entrance = remember { Animatable(0f) }
                    LaunchedEffect(Unit) { entrance.animateTo(1f, tween(190)) }
                    LazyColumn(
                        Modifier.fillMaxSize().graphicsLayer {
                            alpha = .65f + .35f * entrance.value
                            translationY = 8.dp.toPx() * (1f - entrance.value)
                        },
                        contentPadding = PaddingValues(top = 4.dp, bottom = 20.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        item {
                            PageTitle(
                                when (mainPage(tab)) {
                                    "概览" -> "我的云空间"
                                    "文件" -> "文件库"
                                    "传输" -> "传输中心"
                                    else -> "设置"
                                }
                            )
                        }
                        if (!cloud.signedIn && tab != "设置") {
                            item {
                                EmptyPanel(R.drawable.ic_cloud, "连接你的私有云", "在设置中输入服务端地址、用户名和密码。")
                                Button(
                                    onClick = { go("设置") },
                                    modifier = Modifier.padding(top = 10.dp),
                                ) {
                                    Text("连接服务器")
                                }
                            }
                            return@LazyColumn
                        }
                        when (tab) {
                            "概览" -> {
                                item { StorageHero(destinations, overview.has("roots")) }
                                item { SectionTitle("上传到云端") }
                                item {
                                    UploadActions(
                                        uploadEnabled,
                                        { launchUpload(true) },
                                        { launchUpload(false) },
                                    )
                                }
                                item { TargetMenu(destination, writable, ::chooseTarget) }
                                item { SectionTitle("最近文件", "全部文件") { go("文件") } }
                                val recent = overview.optJSONArray("recent")?.objects().orEmpty()
                                if (recent.isEmpty())
                                    item {
                                        EmptyPanel(R.drawable.ic_file, "暂无最近文件", "上传后的文件会显示在这里。")
                                    }
                                items(recent, key = { it.text("id") }) { f ->
                                    FileRow(cloud, f, false, { preview = f }, null)
                                }
                            }
                            "文件",
                            "照片",
                            "视频",
                            "AI 搜索" -> {
                                item {
                                    PageTabs(
                                        listOf(
                                            "文件" to "全部",
                                            "照片" to "照片",
                                            "视频" to "视频",
                                            "AI 搜索" to "AI 搜索",
                                        ),
                                        tab,
                                        ::go,
                                    )
                                }
                                if (tab == "AI 搜索") {
                                    item {
                                        Panel {
                                            OutlinedTextField(
                                                search,
                                                { search = it },
                                                label = { Text("描述要找的图片") },
                                                leadingIcon = { Glyph(R.drawable.ic_spark) },
                                                modifier = Modifier.fillMaxWidth(),
                                            )
                                            Button(
                                                enabled = search.isNotBlank() && !loading,
                                                onClick = { searchAI() },
                                            ) {
                                                Text(if (loading) "搜索中…" else "搜索图片")
                                            }
                                        }
                                    }
                                    items(hits) { h ->
                                        val f = h.getJSONObject("file")
                                        FileRow(
                                            cloud,
                                            f,
                                            false,
                                            { preview = f },
                                            null,
                                            "相似度 %.3f".format(h.optDouble("score")),
                                        )
                                    }
                                } else {
                                    item {
                                        OutlinedTextField(
                                            search,
                                            { search = it },
                                            singleLine = true,
                                            modifier = Modifier.fillMaxWidth(),
                                            shape = RoundedCornerShape(16.dp),
                                            placeholder = { Text("搜索文件") },
                                            leadingIcon = { Glyph(R.drawable.ic_search) },
                                        )
                                    }
                                    if (tab == "文件")
                                        item {
                                            Row(
                                                Modifier.horizontalScroll(rememberScrollState()),
                                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                            ) {
                                                destinations.forEach { drive ->
                                                    FilterChip(
                                                        browsing == drive,
                                                        {
                                                            root = drive.text("id")
                                                            parent = "."
                                                            search = ""
                                                        },
                                                        label = { Text(drive.text("name")) },
                                                        leadingIcon = {
                                                            Glyph(
                                                                R.drawable.ic_drive,
                                                                Modifier.size(16.dp),
                                                            )
                                                        },
                                                    )
                                                }
                                            }
                                            if (canGoUp)
                                                TextButton(onClick = ::upDirectory) {
                                                    Glyph(R.drawable.ic_back, Modifier.size(16.dp))
                                                    Spacer(Modifier.width(6.dp))
                                                    Text(
                                                        "上级目录 · " +
                                                            (if (parent == ".") "Data"
                                                            else parent.substringAfterLast('/'))
                                                    )
                                                }
                                        }
                                    item {
                                        if (selected.isNotEmpty())
                                            Button(
                                                onClick = {
                                                    requestDownload(
                                                        files.orEmpty().filter {
                                                            it.text("id") in selected
                                                        }
                                                    )
                                                }
                                            ) {
                                                Glyph(R.drawable.ic_down, Modifier.size(18.dp))
                                                Spacer(Modifier.width(8.dp))
                                                Text("下载所选（${selected.size}）")
                                            }
                                        else
                                            Row(
                                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                                            ) {
                                                FilledTonalButton(
                                                    enabled = uploadEnabled,
                                                    onClick = { launchUpload(true) },
                                                ) {
                                                    Text("相册上传")
                                                }
                                                OutlinedButton(
                                                    enabled = uploadEnabled,
                                                    onClick = { launchUpload(false) },
                                                ) {
                                                    Text("文件上传")
                                                }
                                            }
                                    }
                                    if (listError != null)
                                        item {
                                            Panel {
                                                Text(
                                                    listError.orEmpty(),
                                                    color = MaterialTheme.colorScheme.error,
                                                )
                                                TextButton(onClick = { tick++ }) { Text("重新加载") }
                                            }
                                        }
                                    else if (files == null)
                                        item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
                                    else if (files.orEmpty().isEmpty())
                                        item {
                                            EmptyPanel(
                                                R.drawable.ic_folder,
                                                if (search.isBlank()) "这里还没有文件" else "没有匹配的文件",
                                                if (search.isBlank()) "可从相册或手机文件中选择内容上传。"
                                                else "试试其他文件名。",
                                            )
                                        }
                                    items(files.orEmpty(), key = { it.text("id") }) { f ->
                                        val id = f.text("id")
                                        val folder = f.text("kind") == "folder"
                                        FileRow(
                                            cloud,
                                            f,
                                            id in selected,
                                            {
                                                if (folder) {
                                                    root = f.text("root")
                                                    parent = f.text("path")
                                                    search = ""
                                                } else preview = f
                                            },
                                            if (folder) null
                                            else {
                                                {
                                                    selected =
                                                        if (id in selected) selected - id
                                                        else selected + id
                                                }
                                            },
                                        )
                                    }
                                }
                            }
                            "测速" -> {
                                item { TransferTabs(tab, ::go) }
                                item { NetworkSpeedPanel(cloud) }
                            }
                            "上传",
                            "下载" -> {
                                item { TransferTabs(tab, ::go) }
                                if (tab == "上传") {
                                    item {
                                        UploadActions(
                                            uploadEnabled,
                                            { launchUpload(true) },
                                            { launchUpload(false) },
                                        )
                                    }
                                    item { TargetMenu(destination, writable, ::chooseTarget) }
                                    if (preparing)
                                        item {
                                            Text("正在准备所选文件…")
                                            LinearProgressIndicator(Modifier.fillMaxWidth())
                                        }
                                } else
                                    item {
                                        Panel {
                                            Row(
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                            ) {
                                                Glyph(R.drawable.ic_down)
                                                Column {
                                                    Text(
                                                        "自动保存到手机",
                                                        style = MaterialTheme.typography.labelLarge,
                                                    )
                                                    Text(
                                                        PhoneDownloads.location,
                                                        style = MaterialTheme.typography.bodyMedium,
                                                    )
                                                }
                                            }
                                        }
                                    }
                                if (tasks.isEmpty())
                                    item {
                                        EmptyPanel(
                                            R.drawable.ic_transfer,
                                            "暂无${tab}任务",
                                            if (tab == "上传") "选择照片或文件即可开始上传。"
                                            else "在文件预览中点「下载」即可保存。",
                                        )
                                    }
                                items(tasks, key = { it.text("id") }) { j ->
                                    TransferCard(
                                        j,
                                        if (tab == "上传")
                                            destinations
                                                .find { it.text("dataRoot") == j.text("root") }
                                                ?.text("name")
                                        else if (j.optBoolean("managed")) PhoneDownloads.location
                                        else null,
                                        pause = {
                                            runTask {
                                                withContext(Dispatchers.IO) { Jobs.pause(c, j) }
                                            }
                                        },
                                        resume = {
                                            Jobs.resume(c, j)
                                            tick++
                                        },
                                        remove = { confirming = j },
                                        open = {
                                            runTask {
                                                val uri = Uri.parse(j.text("uri"))
                                                val mime =
                                                    j.text("mime").ifBlank {
                                                        c.contentResolver.getType(uri) ?: "*/*"
                                                    }
                                                try {
                                                    c.startActivity(
                                                        Intent(Intent.ACTION_VIEW)
                                                            .setDataAndType(uri, mime)
                                                            .addFlags(
                                                                Intent
                                                                    .FLAG_GRANT_READ_URI_PERMISSION
                                                            )
                                                    )
                                                } catch (
                                                    _: android.content.ActivityNotFoundException) {
                                                    message =
                                                        if (j.optBoolean("managed"))
                                                            "手机没有能打开此文件的应用，文件已保存在 " +
                                                                PhoneDownloads.location
                                                        else "手机没有能打开此文件的应用"
                                                }
                                            }
                                        },
                                    )
                                }
                            }
                            "设置" -> {
                                item {
                                    AccountPanel(
                                        cloud,
                                        address,
                                        { address = it },
                                        username,
                                        { username = it },
                                        password,
                                        { password = it },
                                        connecting,
                                        login = {
                                            connecting = true
                                            runTask {
                                                try {
                                                    cloud =
                                                        withContext(Dispatchers.IO) {
                                                            Cloud.connect(
                                                                c,
                                                                address,
                                                                username,
                                                                password,
                                                            )
                                                        }
                                                    username = cloud.username
                                                    password = ""
                                                    go("概览")
                                                    message = "已登录私有云"
                                                } finally {
                                                    connecting = false
                                                }
                                            }
                                        },
                                        change = { changingPassword = true },
                                        logout = {
                                            runTask {
                                                signedOut(
                                                    withContext(Dispatchers.IO) { cloud.logout(c) }
                                                )
                                            }
                                        },
                                    )
                                }
                                item {
                                    Panel {
                                        SectionTitle("文件存储")
                                        if (cloud.signedIn)
                                            TargetMenu(destination, writable, ::chooseTarget)
                                        Text("手机下载位置", style = MaterialTheme.typography.labelLarge)
                                        Text(
                                            PhoneDownloads.location,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                }
                                item {
                                    Panel {
                                        SectionTitle("照片自动备份")
                                        val saved = c.getSharedPreferences("backup", 0)
                                        val drive =
                                            writable.find {
                                                it.text("dataRoot") ==
                                                    saved.getString("root", "data") &&
                                                    saved.getString("server", "") == cloud.address
                                            }
                                        Text(
                                            if (backup == null) "开启后，每 30 分钟检查所选相册目录。"
                                            else
                                                "备份文件夹 · " +
                                                    (Uri.parse(backup)
                                                        .lastPathSegment
                                                        ?.substringAfterLast(':') ?: "") +
                                                    " · " +
                                                    (drive?.text("name") ?: "原备份目标未连接"),
                                            style = MaterialTheme.typography.bodyMedium,
                                        )
                                        OutlinedButton(
                                            enabled = destination != null,
                                            onClick = {
                                                pickerRoot = destination!!.text("dataRoot")
                                                pickerServer = cloud.address
                                                backupPicker.launch(null)
                                            },
                                        ) {
                                            Text(if (backup == null) "选择备份目录" else "更换备份目录")
                                        }
                                        if (backup != null)
                                            TextButton(
                                                onClick = {
                                                    PhotoBackup.configure(c, null)
                                                    backup = null
                                                }
                                            ) {
                                                Text("关闭备份")
                                            }
                                    }
                                }
                                item {
                                    Panel {
                                        SectionTitle("后台传输 · ColorOS")
                                        val pm = c.getSystemService(PowerManager::class.java)
                                        Text(
                                            "电池优化" +
                                                (if (
                                                    pm.isIgnoringBatteryOptimizations(c.packageName)
                                                )
                                                    "已豁免"
                                                else "已开启"),
                                            style = MaterialTheme.typography.bodyMedium,
                                        )
                                        Row {
                                            TextButton(
                                                onClick = {
                                                    openSystem(
                                                        c,
                                                        listOf(
                                                            Intent(
                                                                Settings
                                                                    .ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS
                                                            )
                                                        ),
                                                    )
                                                }
                                            ) {
                                                Text("电池设置")
                                            }
                                            TextButton(onClick = { oemSettings(c) }) {
                                                Text("自启动与后台运行")
                                            }
                                        }
                                        Row {
                                            TextButton(
                                                onClick = {
                                                    openSystem(
                                                        c,
                                                        listOf(
                                                            Intent(
                                                                    Settings
                                                                        .ACTION_APP_NOTIFICATION_SETTINGS
                                                                )
                                                                .putExtra(
                                                                    Settings.EXTRA_APP_PACKAGE,
                                                                    c.packageName,
                                                                )
                                                        ),
                                                    )
                                                }
                                            ) {
                                                Text("通知权限")
                                            }
                                            TextButton(onClick = { openSystem(c, emptyList()) }) {
                                                Text("网络权限")
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    if (changingPassword && cloud.signedIn) {
        PasswordDialog(
            cloud,
            onClose = { changingPassword = false },
            onSaved = {
                cloud = it
                changingPassword = false
                message = "密码已更新，其他设备需重新登录"
            },
        )
    }
    if (!incoming.isNullOrEmpty() && cloud.signedIn) {
        val names by
            produceState(emptyList<String>(), incoming) {
                value =
                    withContext(Dispatchers.IO) {
                        incoming.take(3).mapNotNull { uri ->
                            runCatching {
                                    c.contentResolver
                                        .query(
                                            uri,
                                            arrayOf(android.provider.OpenableColumns.DISPLAY_NAME),
                                            null,
                                            null,
                                            null,
                                        )
                                        ?.use { if (it.moveToFirst()) it.getString(0) else null }
                                }
                                .getOrNull()
                        }
                    }
            }
        AlertDialog(
            onDismissRequest = consumeShare,
            title = { Text("上传分享的 ${incoming.size} 项") },
            text = {
                Column {
                    names.forEach {
                        Text(
                            it,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                    if (online == false) Text("连接服务器失败，请检查网络后重试。")
                    else if (!overview.has("roots"))
                        LinearProgressIndicator(Modifier.fillMaxWidth())
                    else TargetMenu(defaultDrive, writable, ::chooseTarget)
                }
            },
            confirmButton = {
                Button(
                    enabled = defaultDrive != null && !preparing,
                    onClick = {
                        pickerRoot = defaultDrive!!.text("dataRoot")
                        pickerServer = cloud.address
                        enqueue(incoming)
                        consumeShare()
                    },
                ) {
                    Text("上传")
                }
            },
            dismissButton = { TextButton(onClick = consumeShare) { Text("取消") } },
        )
    }
    preview?.let { f ->
        AlertDialog(
            onDismissRequest = { preview = null },
            title = { Text(f.text("name"), maxLines = 2, overflow = TextOverflow.Ellipsis) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState())) {
                    when (f.text("kind")) {
                        "images" ->
                            AsyncImage(
                                model = imageModel(c, cloud, "files/" + f.text("id") + "/preview"),
                                contentDescription = f.text("name"),
                                modifier = Modifier.fillMaxWidth().height(260.dp),
                                contentScale = ContentScale.Fit,
                            )
                        "videos",
                        "audio" ->
                            AndroidView(
                                factory = { ctx ->
                                    VideoView(ctx).apply {
                                        setVideoURI(
                                            Uri.parse(
                                                cloud.url("files/" + f.text("id") + "/preview")
                                            ),
                                            cloud.headers(),
                                        )
                                        setMediaController(
                                            MediaController(ctx).also { it.setAnchorView(this) }
                                        )
                                        setOnPreparedListener { start() }
                                    }
                                },
                                modifier = Modifier.fillMaxWidth().height(210.dp),
                                onRelease = { it.stopPlayback() },
                            )
                    }
                    Text(
                        f.text("path") + " · " + sizeText(f.optLong("size")),
                        style = MaterialTheme.typography.bodySmall,
                    )
                    if (f.text("kind") == "images" && isArchive(f.text("root")))
                        TextButton(
                            onClick = {
                                preview = null
                                searchAI(f.text("id"))
                            }
                        ) {
                            Text("相似图片")
                        }
                }
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        preview = null
                        requestDownload(listOf(f))
                    }
                ) {
                    Text("下载")
                }
            },
            dismissButton = { TextButton(onClick = { preview = null }) { Text("关闭") } },
        )
    }
    confirming?.let { j ->
        AlertDialog(
            onDismissRequest = { confirming = null },
            title = { Text("移除传输任务") },
            text = { Text(j.text("name")) },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirming = null
                        runTask { withContext(Dispatchers.IO) { Jobs.remove(c, j) } }
                    }
                ) {
                    Text("移除")
                }
            },
            dismissButton = { TextButton(onClick = { confirming = null }) { Text("保留") } },
        )
    }
}

private fun imageModel(c: Context, cloud: Cloud, route: String) =
    ImageRequest.Builder(c)
        .data(cloud.url(route))
        .apply { cloud.headers().forEach { (k, v) -> addHeader(k, v) } }
        .crossfade(true)
        .build()

@Composable
private fun FileRow(
    cloud: Cloud,
    f: JSONObject,
    checked: Boolean,
    onOpen: () -> Unit,
    onCheck: (() -> Unit)?,
    detail: String? = null,
) {
    val colors = MaterialTheme.colorScheme
    val kind = f.text("kind")
    val icon =
        when (kind) {
            "folder" -> R.drawable.ic_folder
            "images" -> R.drawable.ic_images
            "videos" -> R.drawable.ic_film
            "audio" -> R.drawable.ic_audio
            else -> R.drawable.ic_file
        }
    Surface(
        onClick = onOpen,
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        color = if (checked) colors.primaryContainer else colors.surface,
        border = BorderStroke(1.dp, if (checked) colors.primary else colors.outlineVariant),
    ) {
        Row(
            Modifier.padding(start = 12.dp, end = 8.dp, top = 9.dp, bottom = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                Modifier.size(42.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .background(
                        when (kind) {
                            "images",
                            "videos" -> colors.tertiaryContainer
                            "folder" -> colors.primaryContainer
                            else -> colors.secondaryContainer
                        }
                    ),
                contentAlignment = Alignment.Center,
            ) {
                Glyph(icon)
                if (f.text("source") != "mounted" && kind in listOf("images", "videos"))
                    AsyncImage(
                        model =
                            imageModel(
                                LocalContext.current,
                                cloud,
                                "files/" + f.text("id") + "/thumbnail",
                            ),
                        contentDescription = null,
                        modifier = Modifier.fillMaxSize(),
                        contentScale = ContentScale.Crop,
                    )
            }
            Column(Modifier.weight(1f)) {
                Text(
                    f.text("name"),
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    detail
                        ?: (f.text("parent")
                            .takeIf { it.isNotBlank() && it != "." }
                            ?.let { "$it · " }
                            .orEmpty() +
                            when (f.text("sizeStatus")) {
                                "pending" -> "统计中…"
                                "partial" -> "至少 " + sizeText(f.optLong("size"))
                                else -> sizeText(f.optLong("size"))
                            }),
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    color = colors.onSurfaceVariant,
                )
            }
            if (onCheck != null)
                Checkbox(
                    checked = checked,
                    onCheckedChange = { onCheck() },
                    modifier = Modifier.semantics { contentDescription = "选择 " + f.text("name") },
                )
            else Glyph(R.drawable.ic_next, Modifier.padding(end = 4.dp).size(14.dp))
        }
    }
}

private fun openSystem(c: Context, candidates: List<Intent>) {
    for (intent in
        candidates +
            Intent(
                Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                Uri.parse("package:" + c.packageName),
            )) {
        if (
            runCatching {
                    c.startActivity(intent)
                    true
                }
                .getOrDefault(false)
        )
            return
    }
}

private fun oemSettings(c: Context) {
    val intents =
        listOf(
                "com.coloros.safecenter" to
                    "com.coloros.safecenter.permission.startup.StartupAppListActivity",
                "com.oplus.battery" to "com.oplus.powermanager.fuelgaue.PowerUsageModelActivity",
                "com.coloros.oppoguardelf" to
                    "com.coloros.powermanager.fuelgaue.PowerUsageModelActivity",
            )
            .map { (p, k) ->
                Intent().setComponent(ComponentName(p, k)).putExtra("packageName", c.packageName)
            }
    openSystem(c, intents)
}
