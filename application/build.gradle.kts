plugins {
    kotlin("jvm") version "2.3.21"
    id("org.jlleitschuh.gradle.ktlint") version "14.2.0"
    id("com.diffplug.spotless") version "8.10.2"
    kotlin("plugin.spring") version "2.3.21"
    id("org.springframework.boot") version "4.1.1"
    id("io.spring.dependency-management") version "1.1.7"
    kotlin("plugin.jpa") version "2.3.21"
}

group = "team.startup"
version = "0.25.0"

java {
    toolchain {
        languageVersion = JavaLanguageVersion.of(21)
    }
}

repositories {
    mavenCentral()
}

extra["springCloudVersion"] = "2025.1.3"

dependencies {
    implementation("org.springframework.kafka:spring-kafka")
    implementation("org.postgresql:postgresql")
    runtimeOnly("org.flywaydb:flyway-database-postgresql")
    testImplementation("org.testcontainers:testcontainers-postgresql")
    testImplementation("org.testcontainers:testcontainers-kafka")
    implementation("org.springdoc:springdoc-openapi-starter-webmvc-ui:3.1.1")
    testImplementation("org.testcontainers:testcontainers-junit-jupiter")
    testImplementation("io.kotest:kotest-runner-junit5:5.9.1")
    testImplementation("io.kotest:kotest-assertions-core:5.9.1")
    testImplementation("org.springframework.boot:spring-boot-testcontainers")
    implementation("org.springframework.boot:spring-boot-starter-actuator")
    implementation("org.springframework.boot:spring-boot-starter-data-jpa")
    implementation("org.springframework.boot:spring-boot-starter-data-redis")
    implementation("org.springframework.boot:spring-boot-starter-flyway")
    implementation("org.springframework.boot:spring-boot-starter-security")
    implementation("org.springframework.boot:spring-boot-starter-validation")
    implementation("org.springframework.boot:spring-boot-starter-webmvc")
    implementation("org.jetbrains.kotlin:kotlin-reflect")
    implementation("org.springframework.cloud:spring-cloud-starter-circuitbreaker-resilience4j")
    implementation("org.springframework.cloud:spring-cloud-starter-netflix-eureka-client")
    implementation("org.springframework.cloud:spring-cloud-starter-openfeign")
    implementation("tools.jackson.module:jackson-module-kotlin")
    runtimeOnly("io.micrometer:micrometer-registry-prometheus")
    // 들어온 W3C traceparent를 잇고(없으면 새로 시작) traceId·spanId를 MDC에 둔다. Feign 호출에도 traceparent를 싣는다.
    implementation("org.springframework.boot:spring-boot-micrometer-tracing-opentelemetry")
    implementation("io.micrometer:micrometer-tracing-bridge-otel")
    // span을 OTLP/HTTP로 내보낸다. OTLP_TRACING_ENDPOINT가 비면 내보내지 않는다(OtlpTracingConfig).
    // spring-boot-starter-opentelemetry는 OTLP 메트릭 레지스트리까지 가져오므로 exporter만 넣는다
    implementation("io.opentelemetry:opentelemetry-exporter-otlp")
    implementation("io.github.openfeign:feign-micrometer")
    implementation("net.logstash.logback:logstash-logback-encoder:9.0")
    testImplementation("org.springframework.boot:spring-boot-starter-data-jpa-test")
    testImplementation("org.springframework.boot:spring-boot-starter-data-redis-test")
    testImplementation("org.springframework.boot:spring-boot-starter-flyway-test")
    testImplementation("org.springframework.boot:spring-boot-starter-security-test")
    testImplementation("org.springframework.boot:spring-boot-starter-validation-test")
    testImplementation("org.springframework.boot:spring-boot-starter-webmvc-test")
    testImplementation("org.jetbrains.kotlin:kotlin-test-junit5")
    testRuntimeOnly("org.junit.platform:junit-platform-launcher")
}

dependencyManagement {
    imports {
        mavenBom("org.springframework.cloud:spring-cloud-dependencies:${property("springCloudVersion")}")
    }
}

kotlin {
    compilerOptions {
        freeCompilerArgs.addAll("-Xjsr305=strict", "-Xannotation-default-target=param-property", "-Xemit-jvm-type-annotations")
    }
}

allOpen {
    annotation("jakarta.persistence.Entity")
    annotation("jakarta.persistence.MappedSuperclass")
    annotation("jakarta.persistence.Embeddable")
}

fun topLevelClass(path: String) = path.removeSuffix(".class").substringBefore('$')

tasks.withType<Test> {
    useJUnitPlatform()
    // 테스트 클래스마다 뜬 Spring 컨텍스트가 캐시에 쌓여, 나누지 않고 돌리면 기본 힙 512MB 로는 OutOfMemoryError 가 난다.
    maxHeapSize = "2g"
    systemProperty("application.internal-token", "test-token")
    // CI 가 테스트를 여러 러너로 나눠 돌린다. 형식은 "번호/전체" (예: -PciTestShard=2/4).
    providers.gradleProperty("ciTestShard").orNull?.let { shard ->
        val (index, total) = shard.split("/").map(String::toInt)
        require(index in 1..total) { "Unknown ciTestShard: $shard" }
        inputs.property("ciTestShard", shard)
        // 컴파일된 클래스 크기의 제곱을 무게로 보고, 큰 클래스부터 가장 가벼운 shard 에 넣는다. 새 테스트 클래스는 자동으로 들어간다.
        // 제곱하면 혼자 2분 넘게 걸리는 가장 큰 클래스의 shard 에 다른 클래스가 덜 붙는다.
        // ponytail: 크기는 실행 시간의 어림값이다. 작지만 오래 걸리는 클래스가 있으면 그 shard 가 길어진다.
        val shardByClass by lazy {
            val weights = mutableMapOf<String, Long>()
            testClassesDirs.asFileTree.visit {
                if (!isDirectory) weights.merge(topLevelClass(path), size, Long::plus)
            }
            val loads = LongArray(total + 1)
            weights.entries.sortedWith(compareBy({ -it.value }, { it.key })).associate { (className, weight) ->
                // 가장 큰 클래스가 린트도 돌리는 1번 shard 에 가지 않도록 뒤에서부터 채운다.
                val lightest = (total downTo 1).minBy { loads[it] }
                loads[lightest] += weight * weight
                className to lightest
            }
        }
        // 배정표에 없는 항목(없는 클래스 폴더 등)은 빠뜨리지 않고 그대로 둔다.
        exclude { element -> !element.isDirectory && (shardByClass[topLevelClass(element.path)] ?: index) != index }
        outputs.doNotCacheIf("CI shards must execute their tests") { true }
    }
}

noArg {
    annotation("jakarta.persistence.Entity")
    annotation("jakarta.persistence.MappedSuperclass")
    annotation("jakarta.persistence.Embeddable")
}

ktlint { version.set("1.8.0") }

spotless {
    kotlin {
        target("src/**/*.kt")
        targetExclude("**/build/**")
        ktlint("1.8.0")
        trimTrailingWhitespace()
        endWithNewline()
    }
    kotlinGradle {
        target("*.gradle.kts")
        ktlint("1.8.0")
    }
}
