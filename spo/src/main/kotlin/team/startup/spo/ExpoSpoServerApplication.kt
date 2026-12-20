package team.startup.spo

import org.springframework.boot.autoconfigure.SpringBootApplication
import org.springframework.boot.runApplication

@SpringBootApplication
class ExpoSpoServerApplication

fun main(args: Array<String>) {
    runApplication<ExpoSpoServerApplication>(*args)
}
