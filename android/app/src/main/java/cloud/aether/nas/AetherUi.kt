package cloud.aether.nas

import androidx.annotation.DrawableRes
import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

private val Day =
    lightColorScheme(
        primary = Color(0xFF345FCB),
        onPrimary = Color.White,
        primaryContainer = Color(0xFFE7EFFF),
        onPrimaryContainer = Color(0xFF234EAB),
        secondary = Color(0xFF346F93),
        secondaryContainer = Color(0xFFDFF1FA),
        onSecondaryContainer = Color(0xFF245675),
        tertiary = Color(0xFF6959A4),
        tertiaryContainer = Color(0xFFEEE9FB),
        onTertiaryContainer = Color(0xFF514187),
        background = Color(0xFFF5F7FB),
        onBackground = Color(0xFF19273D),
        surface = Color.White,
        onSurface = Color(0xFF19273D),
        surfaceTint = Color(0xFF345FCB),
        surfaceContainerLowest = Color.White,
        surfaceContainerLow = Color(0xFFF7F9FE),
        surfaceContainer = Color(0xFFF1F4F9),
        surfaceContainerHigh = Color(0xFFEDF2FA),
        surfaceContainerHighest = Color(0xFFE4EBF5),
        surfaceVariant = Color(0xFFEEF2F8),
        onSurfaceVariant = Color(0xFF546780),
        outline = Color(0xFF798BA4),
        outlineVariant = Color(0xFFDCE4EF),
    )
private val Night =
    darkColorScheme(
        primary = Color(0xFFAAC4FF),
        primaryContainer = Color(0xFF263C60),
        onPrimaryContainer = Color(0xFFD9E6FF),
        secondaryContainer = Color(0xFF203F50),
        onSecondaryContainer = Color(0xFFC4EAFB),
        tertiaryContainer = Color(0xFF3D3558),
        onTertiaryContainer = Color(0xFFE2D8FF),
        background = Color(0xFF101824),
        onBackground = Color(0xFFE4EDF9),
        surface = Color(0xFF192535),
        onSurface = Color(0xFFE4EDF9),
        surfaceTint = Color(0xFFAAC4FF),
        surfaceContainerLowest = Color(0xFF101824),
        surfaceContainerLow = Color(0xFF172333),
        surfaceContainer = Color(0xFF1D2B3E),
        surfaceContainerHigh = Color(0xFF223147),
        surfaceContainerHighest = Color(0xFF2A3C53),
        surfaceVariant = Color(0xFF223147),
        onSurfaceVariant = Color(0xFFB1C1D6),
        outline = Color(0xFF8297B3),
        outlineVariant = Color(0xFF324259),
    )

@Composable
internal fun AetherTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) Night else Day, content = content)
}

@Composable
internal fun Glyph(
    @DrawableRes id: Int,
    modifier: Modifier = Modifier.size(22.dp),
    description: String? = null,
) {
    Icon(painterResource(id), contentDescription = description, modifier = modifier)
}

internal fun mainPage(tab: String) =
    when (tab) {
        "上传",
        "下载",
        "测速" -> "传输"
        "文件",
        "照片",
        "视频",
        "AI 搜索" -> "文件"
        else -> tab
    }

@Composable
internal fun MainNavigation(tab: String, side: Boolean = false, choose: (String) -> Unit) {
    val pages =
        listOf(
            "概览" to R.drawable.ic_home,
            "文件" to R.drawable.ic_folder,
            "传输" to R.drawable.ic_transfer,
            "设置" to R.drawable.ic_settings,
        )
    if (side) {
        NavigationRail(
            containerColor = MaterialTheme.colorScheme.surface,
            windowInsets = WindowInsets(0, 0, 0, 0),
        ) {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                pages.forEach { (name, icon) ->
                    NavigationRailItem(
                        selected = mainPage(tab) == name,
                        onClick = { choose(name) },
                        icon = { Glyph(icon) },
                        label = { Text(name) },
                        colors =
                            NavigationRailItemDefaults.colors(
                                indicatorColor = MaterialTheme.colorScheme.primaryContainer,
                                selectedIconColor = MaterialTheme.colorScheme.primary,
                                selectedTextColor = MaterialTheme.colorScheme.primary,
                            ),
                    )
                }
            }
        }
        return
    }
    Surface(color = MaterialTheme.colorScheme.surface) {
        Column {
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            NavigationBar(
                containerColor = Color.Transparent,
                windowInsets =
                    WindowInsets.safeDrawing.only(
                        WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal
                    ),
            ) {
                pages.forEach { (name, icon) ->
                    NavigationBarItem(
                        selected = mainPage(tab) == name,
                        onClick = { choose(name) },
                        icon = { Glyph(icon) },
                        label = { Text(name) },
                        colors =
                            NavigationBarItemDefaults.colors(
                                indicatorColor = MaterialTheme.colorScheme.primaryContainer,
                                selectedIconColor = MaterialTheme.colorScheme.primary,
                                selectedTextColor = MaterialTheme.colorScheme.primary,
                                unselectedIconColor = MaterialTheme.colorScheme.onSurfaceVariant,
                            ),
                    )
                }
            }
        }
    }
}

@Composable
internal fun ContentFrame(
    modifier: Modifier,
    side: Boolean,
    tab: String,
    choose: (String) -> Unit,
    content: @Composable () -> Unit,
) {
    Row(modifier) {
        if (side) MainNavigation(tab, side = true, choose = choose)
        Box(Modifier.weight(1f).fillMaxHeight(), contentAlignment = Alignment.TopCenter) {
            content()
        }
    }
}

@Composable
internal fun BrandHeader(status: String, settings: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 56.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Image(painterResource(R.drawable.aether_mark), null, Modifier.size(34.dp))
        Spacer(Modifier.width(9.dp))
        Text("Aether", fontSize = 22.sp, fontWeight = FontWeight.Bold, letterSpacing = (-1).sp)
        Text(
            " NAS",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.Bold,
            letterSpacing = 1.4.sp,
        )
        Spacer(Modifier.weight(1f))
        TextButton(onClick = settings) {
            Box(
                Modifier.size(7.dp)
                    .background(
                        if (status == "已连接") Color(0xFF2D9578)
                        else MaterialTheme.colorScheme.outline,
                        CircleShape,
                    )
            )
            Spacer(Modifier.width(7.dp))
            Text(
                status,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
internal fun PageTitle(text: String) {
    Text(
        text,
        style = MaterialTheme.typography.headlineMedium,
        fontWeight = FontWeight.Bold,
        modifier = Modifier.padding(top = 4.dp, bottom = 2.dp),
    )
}

@Composable
internal fun SectionTitle(text: String, end: String? = null, onEnd: () -> Unit = {}) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(
            text,
            Modifier.weight(1f),
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.Bold,
        )
        if (end != null)
            TextButton(onClick = onEnd) {
                Text(end)
                Glyph(R.drawable.ic_next, Modifier.size(13.dp))
            }
    }
}

@Composable
internal fun Panel(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Surface(
        modifier.fillMaxWidth(),
        shape = RoundedCornerShape(20.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
    ) {
        Column(
            Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
            content = content,
        )
    }
}

@Composable
internal fun StorageHero(roots: List<JSONObject>, loaded: Boolean) {
    val dark = isSystemInDarkTheme()
    val start = if (dark) Color(0xFF203654) else Color(0xFFE6EEFF)
    val end = if (dark) Color(0xFF314F76) else Color(0xFFD5E8FE)
    val value =
        when {
            !loaded -> "—"
            roots.any { it.text("sizeStatus") == "pending" } -> "统计中"
            else ->
                (if (roots.any { it.text("sizeStatus") == "partial" }) "≥ " else "") +
                    sizeText(roots.sumOf { it.optLong("bytes") })
        }
    BoxWithConstraints(
        Modifier.fillMaxWidth()
            .clip(RoundedCornerShape(24.dp))
            .background(Brush.horizontalGradient(listOf(start, end)))
    ) {
        val wide = maxWidth >= 310.dp && LocalDensity.current.fontScale <= 1.45f
        if (wide)
            Image(
                painterResource(R.drawable.cloud_landscape),
                null,
                Modifier.align(Alignment.BottomEnd).width(maxWidth * .42f).height(112.dp),
                contentScale = ContentScale.FillBounds,
                alpha = if (dark) .65f else .94f,
            )
        Column(
            Modifier.padding(
                start = 21.dp,
                top = 18.dp,
                end = if (wide) maxWidth * .38f else 18.dp,
                bottom = 18.dp,
            )
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Glyph(R.drawable.ic_drive, Modifier.size(16.dp))
                Spacer(Modifier.width(6.dp))
                Text("托管文件占用", style = MaterialTheme.typography.labelLarge)
            }
            Text(
                value,
                style = MaterialTheme.typography.headlineLarge,
                fontWeight = FontWeight.Bold,
                letterSpacing = (-1).sp,
                modifier = Modifier.padding(vertical = 4.dp),
            )
            Text(
                if (loaded) "${roots.size} 个托管目录" else "正在读取目录信息",
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

@Composable
internal fun UploadActions(enabled: Boolean, photos: () -> Unit, files: () -> Unit) {
    @Composable
    fun Action(album: Boolean, modifier: Modifier) {
        val colors = MaterialTheme.colorScheme
        val bg = if (album) colors.primaryContainer else colors.secondaryContainer
        val fg = if (album) colors.onPrimaryContainer else colors.onSecondaryContainer
        Surface(
            onClick = if (album) photos else files,
            modifier = modifier.alpha(if (enabled) 1f else .55f),
            enabled = enabled,
            shape = RoundedCornerShape(20.dp),
            color = bg,
            contentColor = fg,
        ) {
            Column(
                Modifier.padding(horizontal = 15.dp, vertical = 13.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Glyph(
                        if (album) R.drawable.ic_images else R.drawable.ic_folder,
                        Modifier.size(25.dp),
                    )
                    Spacer(Modifier.weight(1f))
                    Glyph(R.drawable.ic_arrow, Modifier.size(15.dp))
                }
                Column {
                    Text(
                        if (album) "相册上传" else "文件上传",
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        if (album) "照片和视频" else "浏览手机文件",
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
        }
    }
    BoxWithConstraints {
        if (maxWidth < 280.dp || LocalDensity.current.fontScale > 1.6f) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Action(true, Modifier.fillMaxWidth())
                Action(false, Modifier.fillMaxWidth())
            }
        } else
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Action(true, Modifier.weight(1f))
                Action(false, Modifier.weight(1f))
            }
    }
}

@Composable
internal fun TargetMenu(
    current: JSONObject?,
    drives: List<JSONObject>,
    onChoose: (JSONObject) -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    Box {
        TextButton(
            enabled = drives.isNotEmpty(),
            onClick = { expanded = true },
            contentPadding = PaddingValues(horizontal = 6.dp),
        ) {
            Glyph(R.drawable.ic_drive, Modifier.size(16.dp))
            Spacer(Modifier.width(6.dp))
            Text(
                current?.let { "上传到 " + it.text("name") + " / Aether / Data" } ?: "请先在网页添加托管目录",
                style = MaterialTheme.typography.labelMedium,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        DropdownMenu(expanded, { expanded = false }) {
            drives.forEach { drive ->
                DropdownMenuItem(
                    text = {
                        Column {
                            Text(drive.text("name"))
                            Text(drive.text("dataPath"), style = MaterialTheme.typography.bodySmall)
                        }
                    },
                    onClick = {
                        onChoose(drive)
                        expanded = false
                    },
                )
            }
        }
    }
}

@Composable
internal fun PageTabs(
    values: List<Pair<String, String>>,
    current: String,
    onChoose: (String) -> Unit,
) {
    Surface(
        Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(15.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        Row(Modifier.selectableGroup().padding(3.dp)) {
            values.forEach { (key, label) ->
                val active = current == key
                val color by
                    animateColorAsState(
                        if (active) MaterialTheme.colorScheme.surface else Color.Transparent,
                        label = "tab",
                    )
                Box(
                    Modifier.weight(1f)
                        .clip(RoundedCornerShape(12.dp))
                        .background(color)
                        .selectable(active, role = Role.Tab, onClick = { onChoose(key) })
                        .heightIn(min = 48.dp)
                        .padding(3.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        label,
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                        color =
                            if (active) MaterialTheme.colorScheme.primary
                            else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

@Composable
internal fun EmptyPanel(icon: Int, text: String, detail: String) {
    Panel {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                Modifier.size(43.dp)
                    .background(
                        MaterialTheme.colorScheme.primaryContainer,
                        RoundedCornerShape(13.dp),
                    ),
                contentAlignment = Alignment.Center,
            ) {
                Glyph(icon)
            }
            Column {
                Text(
                    text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    detail,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
