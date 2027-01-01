plugins {
    kotlin("jvm")
}

// Pure Kotlin on purpose: no Android classes, so the SMS parsing rules can be tested on a plain JVM.
kotlin {
    jvmToolchain(17)
}

dependencies {
    testImplementation(kotlin("test"))
}

tasks.test {
    useJUnitPlatform()
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}
