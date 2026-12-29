package com.github.douglarek.hacknews.modules.installer

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import java.io.File

// InstallCleanupReceiver removes canary APKs left in the app cache as soon
// as this package has been replaced by a successful install, even if the
// user has not opened the new version yet.
class InstallCleanupReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        removeCanaryApks(context.cacheDir)
    }
}

private fun removeCanaryApks(dir: File) {
    val entries = dir.listFiles() ?: return
    for (entry in entries) {
        if (entry.isDirectory) {
            removeCanaryApks(entry)
            continue
        }
        val name = entry.name
        if (name.startsWith("hacknews-") && (name.endsWith(".apk") || name.endsWith(".apk.part"))) {
            entry.delete()
        }
    }
}
