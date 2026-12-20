package team.startup.spo

import org.junit.jupiter.api.Test
import org.springframework.beans.factory.annotation.Autowired
import org.springframework.boot.test.context.SpringBootTest
import org.springframework.boot.webmvc.test.autoconfigure.AutoConfigureMockMvc
import org.springframework.jdbc.core.JdbcTemplate
import org.springframework.test.web.servlet.MockMvc
import org.springframework.test.web.servlet.get
import kotlin.test.assertEquals

// 로컬 Compose PostgreSQL이 떠 있어야 한다(CI도 같은 Compose를 쓴다).
@SpringBootTest
@AutoConfigureMockMvc
class ExpoSpoServerApplicationTests(
    @Autowired private val mockMvc: MockMvc,
    @Autowired private val jdbc: JdbcTemplate,
) {
    @Test
    fun `health is UP`() {
        mockMvc.get("/actuator/health").andExpect {
            status { isOk() }
            jsonPath("$.status") { value("UP") }
        }
    }

    @Test
    fun `flyway applies migrations to the spo schema`() {
        val applied =
            jdbc.queryForObject(
                "SELECT count(*) FROM spo.flyway_schema_history WHERE version = '1' AND success",
                Int::class.java,
            )
        assertEquals(1, applied)
    }
}
