package team.startup.spo.global.logging

import org.junit.jupiter.api.Test
import kotlin.test.assertEquals

class ModuleNameConverterTests {
    @Test
    fun `our code uses the name right after domain or global`() {
        assertEquals("sample", ModuleNameConverter.moduleOf("team.startup.spo.domain.sample.service.SampleService"))
        assertEquals("exception", ModuleNameConverter.moduleOf("team.startup.spo.global.exception.GlobalExceptionHandler"))
    }

    @Test
    fun `other loggers use the parent package and dotless names stay as they are`() {
        assertEquals("spo", ModuleNameConverter.moduleOf("team.startup.spo.ExpoSpoServerApplication"))
        assertEquals("hikari", ModuleNameConverter.moduleOf("com.zaxxer.hikari.HikariDataSource"))
        assertEquals("HttpAccess", ModuleNameConverter.moduleOf(HttpAccessLogFilter.LOGGER_NAME))
    }
}
