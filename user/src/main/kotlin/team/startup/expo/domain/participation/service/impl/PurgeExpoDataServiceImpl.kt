package team.startup.expo.domain.participation.service.impl

import org.springframework.jdbc.core.JdbcTemplate
import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.participation.service.ExpoDeletionLock
import team.startup.expo.domain.participation.service.PurgeExpoDataService

/**
 * `Expo` 서비스의 박람회 삭제가 호출한다. `Expo`는 이 호출이 성공한 뒤에만 자기 행을 지우므로, 실패하면 예외로
 * 끝나 재시도할 수 있어야 하고, 이미 지웠거나 데이터가 없어도 성공해야 한다.
 *
 * 모두 한 트랜잭션이라 중간에 실패하면 삭제 기록과 데이터가 함께 되돌아간다. 입장 기록과 설문 답변은 참가자에
 * `ON DELETE CASCADE`로 걸려 있어 참가자를 지우면 같이 지워지고, 설문 답변 이벤트 기록(`tb_survey_answer_event`), 등록 요청 기록(`tb_registration_request`), 등록 취소 기록(`tb_registration_cancellation`), 등록 아웃박스(`tb_registration_outbox`), 전화 인증 집계 기록(`tb_participant_phone_verification`), 명찰 출력 작업·출력대(`tb_badge_print_job`, `tb_badge_print_station`), 참가자 유형(`tb_expo_participant_type`)은 `expo_id`로 지운다. 문자 이벤트 기록(`tb_sms_try_event`)은 참가자에 `ON DELETE CASCADE`로 걸려 있다.
 */
@Service
class PurgeExpoDataServiceImpl(
    private val jdbcTemplate: JdbcTemplate,
) : PurgeExpoDataService {
    @Transactional
    override fun execute(expoId: String) {
        // 같은 박람회에 대한 쓰기(공유 lock)가 끝나길 기다리고, 이후의 쓰기는 이 트랜잭션이 끝날 때까지 막는다
        jdbcTemplate.query("SELECT pg_advisory_xact_lock(?, hashtext(?))", { _ -> }, ExpoDeletionLock.NAMESPACE, expoId)
        jdbcTemplate.update(
            "INSERT INTO tb_expo_deletion (expo_id, started_at) VALUES (?, (now() AT TIME ZONE 'UTC')) ON CONFLICT (expo_id) DO NOTHING",
            expoId,
        )
        jdbcTemplate.update("DELETE FROM tb_trainee WHERE expo_id = ?", expoId)
        jdbcTemplate.update("DELETE FROM tb_standard_participant WHERE expo_id = ?", expoId)
        // 설문 답변 이벤트 기록은 참가자에 딸려 있지 않아 따로 지운다. 지우지 않으면 삭제된 박람회의 기록이 남는다
        jdbcTemplate.update("DELETE FROM tb_survey_answer_event WHERE expo_id = ?", expoId)
        // 등록 요청 기록과 아웃박스도 참가자에 딸려 있지 않다. 아직 발행하지 않은 이벤트는 지워져 삭제된 박람회의 QR 문자가 나가지 않는다
        jdbcTemplate.update("DELETE FROM tb_registration_request WHERE expo_id = ?", expoId)
        jdbcTemplate.update("DELETE FROM tb_registration_outbox WHERE expo_id = ?", expoId)
        jdbcTemplate.update("DELETE FROM tb_registration_cancellation WHERE expo_id = ?", expoId)
        jdbcTemplate.update("DELETE FROM tb_field_visit_creation WHERE expo_id = ?", expoId)
        jdbcTemplate.update("DELETE FROM tb_field_visit_operation WHERE expo_id = ?", expoId)
        // 전화 인증 집계 기록도 참가자에 딸려 있지 않아 따로 지운다
        jdbcTemplate.update("DELETE FROM tb_participant_phone_verification WHERE expo_id = ?", expoId)
        // 명찰 출력 작업은 이름·소속을 복사해 두므로 지운다. 시도 이력과 재출력 작업은 작업에 딸려 지워진다
        jdbcTemplate.update("DELETE FROM tb_badge_print_job WHERE expo_id = ?", expoId)
        jdbcTemplate.update("DELETE FROM tb_badge_print_station WHERE expo_id = ?", expoId)
        jdbcTemplate.update("DELETE FROM tb_expo_participant_type WHERE expo_id = ?", expoId)
        jdbcTemplate.update("UPDATE tb_expo_deletion SET completed_at = (now() AT TIME ZONE 'UTC') WHERE expo_id = ?", expoId)
    }
}
