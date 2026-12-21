package team.startup.spo.support

import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.net.InetSocketAddress
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors

/** Expo·Form 내부 API를 흉내 내는 로컬 HTTP 서버. 받은 요청을 [requests]에 남긴다. */
object StubProvider {
    const val TOKEN = "stub-internal-token"

    data class Received(
        val path: String,
        val query: String?,
        val internalToken: String?,
        val authorization: String?,
    )

    val requests = CopyOnWriteArrayList<Received>()

    private val server: HttpServer =
        HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0).apply {
            createContext("/") { exchange ->
                val uri = exchange.requestURI
                requests +=
                    Received(
                        uri.path,
                        uri.query,
                        exchange.requestHeaders.getFirst("X-Internal-Token"),
                        exchange.requestHeaders.getFirst("Authorization"),
                    )
                when (uri.path) {
                    "/internal/expo/e1" -> {
                        exchange.json(
                            200,
                            """{"title":"예시 박람회","startedDay":"2030-01-01","finishedDay":"2030-01-02",
                            "participantPhoneVerificationRequired":false,"participantPhoneVerificationRevision":0,"location":null}""",
                        )
                    }

                    "/internal/expo/e1/admin-access" -> {
                        exchange.json(
                            200,
                            """{"expoId":"e1","adminId":1,"permission":"APPLICATION_READ",
                            "policyVersion":"GLOBAL_ADMIN_APPLICATION_READ_V1","scope":"GLOBAL_ADMIN"}""",
                        )
                    }

                    "/internal/expo/broken" -> {
                        exchange.json(500, """{"status":500,"message":"secret upstream detail"}""")
                    }

                    "/internal/expo/malformed" -> {
                        exchange.json(200, """{"title":"secret upstream detail"}""")
                    }

                    "/internal/expo/empty" -> {
                        exchange.json(200, "")
                    }

                    "/internal/expo/slow" -> {
                        Thread.sleep(1500)
                        exchange.json(200, "{}")
                    }

                    "/internal/surveys/e1/public-answers" -> {
                        exchange.json(
                            200,
                            """{"survey":{"id":"s1","expoId":"e1","title":"만족도 조사"},"questionDefinition":"CURRENT",
                            "questions":[{"id":1,"title":"좋았던 점","formType":"SENTENCE","jsonData":null}],
                            "snapshotAt":"2030-01-03T00:00:00.000000Z","totalCount":1,
                            "answers":[{"id":"a1","createdAt":"2030-01-02T01:00:00.000000Z","occupation":null,"answers":{"1":"체험이 좋았어요"}}],
                            "nextCursor":"c2"}""",
                        )
                    }

                    else -> {
                        exchange.json(404, """{"status":404,"message":"not found"}""")
                    }
                }
            }
            // 느린 응답(slow)이 다음 요청을 막지 않게 요청마다 스레드를 쓴다
            executor = Executors.newCachedThreadPool()
            start()
        }

    val url: String = "http://127.0.0.1:${server.address.port}"

    private fun HttpExchange.json(
        status: Int,
        body: String,
    ) {
        val bytes = body.toByteArray()
        responseHeaders.add("Content-Type", "application/json")
        sendResponseHeaders(status, bytes.size.toLong())
        responseBody.use { it.write(bytes) }
    }
}
