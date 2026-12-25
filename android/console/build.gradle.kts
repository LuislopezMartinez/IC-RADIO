plugins {
    id("com.android.application") version "8.7.3"
    id("org.jetbrains.kotlin.android") version "2.0.21"
}

android {
    namespace = "radio.ic.console"
    compileSdk = 35
    buildToolsVersion = "35.0.0"
    ndkVersion = "27.2.12479018"

    defaultConfig {
        applicationId = "radio.ic.console"
        minSdk = 26
        targetSdk = 34
        versionCode = 2
        versionName = "0.25.0"
        testInstrumentationRunner = "radio.ic.console.ConnectionSmokeTest"
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

val consoleJni = layout.buildDirectory.dir("generated/console/jniLibs")
val radioRoot = rootProject.projectDir.parentFile
val sdk = androidComponents.sdkComponents.sdkDirectory
val consoleNdkVersion = android.ndkVersion
val ndkOverride = providers.environmentVariable("ANDROID_NDK_HOME")
val consoleArchitectures = mapOf(
    "arm64-v8a" to ("arm64" to "aarch64-linux-android"),
    "x86_64" to ("amd64" to "x86_64-linux-android"),
)

val buildConsoleTasks = consoleArchitectures.map { (abi, target) ->
    val (goArch, clangTarget) = target
    val library = consoleJni.map { it.file("$abi/libicradio_console.so") }
    tasks.register<Exec>("buildConsole_$goArch") {
        workingDir(radioRoot)
        inputs.files(fileTree(radioRoot.resolve("cmd/ic-radio-mobile")) { include("*.go", "*.c") })
        inputs.dir(radioRoot.resolve("assets/fonts"))
        inputs.dir(radioRoot.resolve("internal"))
        inputs.dir(radioRoot.resolve("vendor/github.com/gen2brain/raylib-go/raylib"))
        inputs.files(radioRoot.resolve("go.mod"), radioRoot.resolve("vendor/modules.txt"))
        inputs.property("ndkVersion", consoleNdkVersion)
        inputs.property("ndkOverride", ndkOverride.orElse(""))
        outputs.file(library)
        doFirst {
            val ndk = ndkOverride.orNull?.let(::file)
                ?: sdk.get().asFile.resolve("ndk/$consoleNdkVersion")
            val os = System.getProperty("os.name").lowercase()
            val host = when {
                os.startsWith("windows") -> "windows-x86_64"
                os.startsWith("mac") -> "darwin-x86_64"
                else -> "linux-x86_64"
            }
            val bin = ndk.resolve("toolchains/llvm/prebuilt/$host/bin")
            val compiler = if (host.startsWith("windows")) "clang.exe" else "clang"
            check(bin.resolve(compiler).isFile) {
                "Install Android NDK $consoleNdkVersion or set ANDROID_NDK_HOME to an NDK r27c installation."
            }
            val output = library.get().asFile
            output.parentFile.mkdirs()
            environment("GOOS", "android")
            environment("GOARCH", goArch)
            environment("CGO_ENABLED", "1")
            environment("CC", "\"${bin.resolve(compiler).absolutePath}\" --target=${clangTarget}26")
            // raylib's Android backend wraps fopen to handle APK assets.
            environment("CGO_LDFLAGS", "-Wl,--wrap=fopen -Wl,-z,defs -Wl,-z,max-page-size=16384")
            commandLine("go", "build", "-mod=vendor", "-trimpath", "-buildmode=c-shared",
                "-o", output.absolutePath, "./cmd/ic-radio-mobile")
        }
    }
}

android.sourceSets["main"].jniLibs.srcDir(consoleJni)
tasks.named("preBuild") { dependsOn(buildConsoleTasks) }

kotlin {
    jvmToolchain(17)
}
