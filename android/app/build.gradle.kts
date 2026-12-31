import java.util.Base64
import org.gradle.api.DefaultTask
import org.gradle.api.file.DirectoryProperty
import org.gradle.api.file.RegularFileProperty
import org.gradle.api.tasks.InputFile
import org.gradle.api.tasks.OutputDirectory
import org.gradle.api.tasks.TaskAction

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

// Sync the repository's default subscription list (sub-input.txt) into the app
// as an asset, so the app starts with the same sources as the CLI without a
// second copy living in the repository.
abstract class SyncDefaultSubs : DefaultTask() {
    @get:InputFile
    abstract val sourceFile: RegularFileProperty

    @get:OutputDirectory
    abstract val outputDir: DirectoryProperty

    @TaskAction
    fun sync() {
        val target = outputDir.get().asFile.resolve("sub-input.txt")
        target.parentFile.mkdirs()
        sourceFile.get().asFile.copyTo(target, overwrite = true)
    }
}

val syncDefaultSubs = tasks.register<SyncDefaultSubs>("syncDefaultSubs") {
    sourceFile.set(rootProject.projectDir.parentFile.resolve("sub-input.txt"))
}

androidComponents {
    onVariants { variant ->
        variant.sources.assets?.addGeneratedSourceDirectory(syncDefaultSubs, SyncDefaultSubs::outputDir)
    }
}

// Release signing: when the CI provides KEYSTORE_BASE64 (a base64 PKCS12/JKS
// keystore) plus its passwords and alias, the release APK is signed with it so
// new builds install over old ones. Without the secrets the release build falls
// back to the debug key, which is fine for sideloading one build at a time.
val releaseKeystoreBase64: String = System.getenv("KEYSTORE_BASE64").orEmpty()
val releaseKeystoreFile = rootProject.layout.buildDirectory.file("signing/release.jks").get().asFile
if (releaseKeystoreBase64.isNotBlank()) {
    releaseKeystoreFile.parentFile.mkdirs()
    releaseKeystoreFile.writeBytes(Base64.getDecoder().decode(releaseKeystoreBase64))
}

android {
    namespace = "com.v2pingo.app"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.v2pingo.app"
        minSdk = 24
        targetSdk = 35
        versionCode = 4
        versionName = "1.3.0"
    }

    signingConfigs {
        if (releaseKeystoreBase64.isNotBlank()) {
            create("release") {
                storeFile = releaseKeystoreFile
                storePassword = System.getenv("KEYSTORE_PASSWORD")
                keyAlias = System.getenv("KEY_ALIAS")
                keyPassword = System.getenv("KEY_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.findByName("release") ?: signingConfigs.getByName("debug")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        compose = true
    }
}

dependencies {
    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.8.7")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation(files("libs/v2pingo.aar"))
}
