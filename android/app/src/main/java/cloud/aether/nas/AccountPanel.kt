package cloud.aether.nas

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.*

@Composable
private fun PasswordField(label: String, value: String, update: (String) -> Unit) {
    OutlinedTextField(
        value,
        update,
        label = { Text(label) },
        modifier = Modifier.fillMaxWidth(),
        singleLine = true,
        visualTransformation = PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
    )
}

@Composable
internal fun AccountPanel(
    cloud: Cloud,
    address: String,
    setAddress: (String) -> Unit,
    username: String,
    setUsername: (String) -> Unit,
    password: String,
    setPassword: (String) -> Unit,
    busy: Boolean,
    login: () -> Unit,
    change: () -> Unit,
    logout: () -> Unit,
) {
    Panel {
        SectionTitle(if (cloud.signedIn) "当前账号" else "登录私有云")
        if (cloud.signedIn) {
            Text(cloud.username, style = MaterialTheme.typography.titleMedium)
            Text(
                cloud.address,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilledTonalButton(onClick = change) { Text("修改密码") }
                TextButton(onClick = logout) { Text("退出登录") }
            }
        } else {
            OutlinedTextField(
                address,
                setAddress,
                label = { Text("服务器地址") },
                placeholder = { Text("http://nas:8787") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            )
            OutlinedTextField(
                username,
                setUsername,
                label = { Text("用户名") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            PasswordField("密码", password, setPassword)
            Button(
                onClick = login,
                enabled =
                    !busy && address.isNotBlank() && username.isNotBlank() && password.isNotEmpty(),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(if (busy) "正在登录…" else "登录")
            }
        }
    }
}

@Composable
internal fun PasswordDialog(cloud: Cloud, onClose: () -> Unit, onSaved: (Cloud) -> Unit) {
    val c = LocalContext.current
    val scope = rememberCoroutineScope()
    var current by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    var confirm by remember { mutableStateOf("") }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    AlertDialog(
        onDismissRequest = { if (!busy) onClose() },
        title = { Text("修改密码") },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text("保存后，此设备保持登录，其他设备需使用新密码登录。", style = MaterialTheme.typography.bodySmall)
                PasswordField("当前密码", current) { current = it }
                PasswordField("新密码", next) { next = it }
                PasswordField("确认新密码", confirm) { confirm = it }
                if (error.isNotEmpty()) Text(error, color = MaterialTheme.colorScheme.error)
            }
        },
        dismissButton = { TextButton(onClick = onClose, enabled = !busy) { Text("取消") } },
        confirmButton = {
            Button(
                enabled =
                    !busy && current.isNotEmpty() && next.isNotEmpty() && confirm.isNotEmpty(),
                onClick = {
                    if (next != confirm) {
                        error = "两次输入的新密码不一致"
                        return@Button
                    }
                    busy = true
                    error = ""
                    scope.launch {
                        try {
                            onSaved(
                                withContext(Dispatchers.IO) {
                                    cloud.changePassword(c, current, next)
                                }
                            )
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: Exception) {
                            error = e.message ?: "保存失败"
                        } finally {
                            busy = false
                        }
                    }
                },
            ) {
                Text(if (busy) "正在保存…" else "保存新密码")
            }
        },
    )
}
