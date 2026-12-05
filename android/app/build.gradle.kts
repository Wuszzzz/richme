plugins { id("com.android.application") }

android {
    namespace = "local.ledger.app"
    compileSdk = 35
    defaultConfig {
        applicationId = "local.ledger.app"
        minSdk = 26
        targetSdk = 35
        versionCode = 1
        versionName = "0.1.0"
    }
}
