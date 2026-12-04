import org.jetbrains.kotlin.gradle.dsl.JvmDefaultMode

plugins {
  alias(libs.plugins.android.library)
  alias(libs.plugins.maven.publish)
  alias(libs.plugins.sort.dependencies)
  alias(libs.plugins.spotless)
  alias(libs.plugins.tapmoc)
}

android {
  namespace = "com.duckduckgo.quack"
  resourcePrefix = "com_duckduckgo_quack_"
  compileSdk { version = release(37) }

  defaultConfig {
    minSdk = 28
    aarMetadata { minCompileSdk = 35 }
  }

  lint {
    warningsAsErrors = true
    checkTestSources = false
  }

  val protocol = rootProject.file("test-data/protocol")
  testOptions.unitTests.all {
    it.systemProperty("quack.protocol", protocol.path)
    it.inputs.dir(protocol).withPropertyName("protocol").withPathSensitivity(PathSensitivity.RELATIVE)
  }
}

tapmoc {
  java(11)
  kotlin(libs.versions.kotlin.get())
  checkDependencies()
}

mavenPublishing {
  publishToMavenCentral(true)
  signAllPublications()
  coordinates(
    groupId = providers.gradleProperty("GROUP").get(),
    artifactId = "android-quack",
    version = providers.gradleProperty("VERSION_NAME").get(),
  )
  pom {
    name = "Quack"
    description = "Actions for Android apps that a CLI calls over adb."
    inceptionYear = "2026"
    url = "https://github.com/duckduckgo/android-quack"
    licenses {
      license {
        name = "Apache License, Version 2.0"
        url = "https://github.com/duckduckgo/android-quack/blob/trunk/LICENSE.md"
        distribution = "repo"
      }
    }
    developers {
      developer {
        id = "duckduckgo"
        name = "DuckDuckGo"
        url = "https://github.com/duckduckgo/"
      }
    }
    scm {
      url = "https://github.com/duckduckgo/android-quack"
      connection = "scm:git:git://github.com/duckduckgo/android-quack.git"
      developerConnection = "scm:git:ssh://git@github.com/duckduckgo/android-quack.git"
    }
  }
}

kotlin {
  explicitApi()
  compilerOptions {
    allWarningsAsErrors = true
    progressiveMode = true
    jvmDefault = JvmDefaultMode.NO_COMPATIBILITY
  }
}

dependencies {
  api(libs.kotlinx.coroutines.android)

  implementation(libs.kotlinx.serialization.json)
  implementation(libs.okio)

  testImplementation(libs.junit)
  testImplementation(libs.kotest.assertions)
  testImplementation(libs.kotest.assertions.json)
  testImplementation(libs.kotlinx.coroutines.test)
  testImplementation(libs.robolectric)
}
