package team.startup.spo.global.logging

import ch.qos.logback.classic.Level
import ch.qos.logback.classic.Logger
import ch.qos.logback.classic.spi.ILoggingEvent
import ch.qos.logback.core.read.ListAppender
import jakarta.servlet.FilterChain
import org.apache.catalina.connector.ClientAbortException
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.slf4j.LoggerFactory
import org.springframework.boot.test.context.runner.ApplicationContextRunner
import org.springframework.boot.web.servlet.FilterRegistrationBean
import org.springframework.mock.web.MockHttpServletRequest
import org.springframework.mock.web.MockHttpServletResponse
import org.springframework.web.servlet.DispatcherServlet
import org.springframework.web.servlet.HandlerMapping
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class HttpAccessLogFilterTests {
    private val logger = LoggerFactory.getLogger(HttpAccessLogFilter.LOGGER_NAME) as Logger
    private val appender = ListAppender<ILoggingEvent>()

    @BeforeEach
    fun attach() {
        appender.start()
        logger.addAppender(appender)
    }

    @AfterEach
    fun detach() {
        logger.detachAppender(appender)
    }

    private fun run(
        uri: String,
        status: Int = 200,
        query: String? = null,
        pattern: String? = null,
        chain: (MockHttpServletRequest) -> Unit = {},
    ) {
        val request = MockHttpServletRequest("GET", uri).apply { queryString = query }
        HttpAccessLogFilter().doFilter(
            request,
            MockHttpServletResponse(),
            FilterChain { req, res ->
                pattern?.let { req.setAttribute(HandlerMapping.BEST_MATCHING_PATTERN_ATTRIBUTE, it) }
                (res as MockHttpServletResponse).status = status
                chain(req as MockHttpServletRequest)
            },
        )
    }

    private fun assertLogged(
        index: Int,
        level: Level,
        message: String,
    ) {
        assertEquals(level, appender.list[index].level)
        assertTrue(Regex("""$message \(\d+ms\)""").matches(appender.list[index].formattedMessage), appender.list[index].formattedMessage)
    }

    @Test
    fun `one line per request with the route template and status`() {
        run("/spo/drafts/abc", pattern = "/spo/drafts/{id}")

        assertEquals(1, appender.list.size)
        assertLogged(0, Level.INFO, """GET /spo/drafts/\{id} status: 200""")
    }

    @Test
    fun `4xx is WARN and 5xx is ERROR`() {
        run("/spo/drafts/abc", status = 403)
        run("/spo/drafts/abc", status = 502)

        assertLogged(0, Level.WARN, "GET /spo/drafts/abc status: 403")
        assertLogged(1, Level.ERROR, "GET /spo/drafts/abc status: 502")
    }

    @Test
    fun `exception thrown past the filter is logged once as 500`() {
        assertFailsWith<IllegalStateException> { run("/boom") { throw IllegalStateException("boom") } }

        assertEquals(1, appender.list.size)
        assertLogged(0, Level.ERROR, "GET /boom status: 500")
    }

    @Test
    fun `client disconnect is logged as 499`() {
        run("/spo/drafts/abc", status = 500) {
            it.setAttribute(DispatcherServlet.EXCEPTION_ATTRIBUTE, ClientAbortException("Broken pipe"))
        }

        assertEquals(1, appender.list.size)
        assertLogged(0, Level.ERROR, "GET /spo/drafts/abc status: 499")
    }

    @Test
    fun `query string is never logged and long paths are cut at 200 chars`() {
        run("/spo/drafts/abc", query = "from=2026-01-01&token=secret")
        run("/" + "a".repeat(300))

        assertFalse(appender.list[0].formattedMessage.contains("?"))
        assertFalse(appender.list[0].formattedMessage.contains("secret"))
        assertEquals(
            200,
            appender.list[1]
                .formattedMessage
                .split(' ')[1]
                .length,
        )
    }

    @Test
    fun `actuator paths are skipped but look-alike paths are not`() {
        run("/actuator")
        run("/actuator/health")
        run("/actuator/prometheus")
        assertTrue(appender.list.isEmpty())

        run("/actuatorx")
        assertEquals(1, appender.list.size)
    }

    @Test
    fun `filter is not registered when logging http-access enabled is false`() {
        val runner = ApplicationContextRunner().withUserConfiguration(HttpAccessLogConfig::class.java)

        runner.run { assertEquals(1, it.getBeansOfType(FilterRegistrationBean::class.java).size) }
        runner
            .withPropertyValues("logging.http-access.enabled=false")
            .run { assertEquals(0, it.getBeansOfType(FilterRegistrationBean::class.java).size) }
    }
}
