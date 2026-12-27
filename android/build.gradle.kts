import java.time.LocalDate

plugins {
    id("com.android.application") version "9.5.3"
}

// The address this package opens (docs/contract.md: 换域名). The app compares it with the one it has kept, and the page
// takes it only in this form, so a slash too many must not get in.
val drive = providers.gradleProperty("drive").get()
require(Regex("https://[\\w.-]+(:\\d+)?").matches(drive)) { "用法：-Pdrive=https://<drive 域名>，结尾没有 /" }

android {
    namespace = "com.niuniu.pan"
    compileSdk = 36
    defaultConfig {
        applicationId = "com.niuniu.pan" // never changes: another one is another app, and the recovery code stays behind
        minSdk = 26
        // From 35 on the app has to keep clear of the system bars and the keyboard by itself, on some Android versions only.
        targetSdk = 34
        // The time, not a number to count up: a phone takes only a package that is not older than the one it has.
        versionCode = (System.currentTimeMillis() / 60_000).toInt()
        versionName = LocalDate.now().toString()
        buildConfigField("String", "DRIVE", "\"$drive\"")
    }
    buildFeatures.buildConfig = true
    buildTypes {
        debug { applicationIdSuffix = ".trial" }
    }
    sourceSets["debug"].assets.directories.add("build/trial/assets") // made by trial.sh
    sourceSets["debug"].res.directories.add("build/trial/res")
}
