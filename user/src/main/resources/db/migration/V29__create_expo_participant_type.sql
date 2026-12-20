-- 박람회별 참가자 유형(#266). 박람회에 행이 없으면 기본 유형(Occupation 9개) 전체를 쓴다. 처음 바꿀 때 기본 유형을 행으로
-- 옮긴 뒤 빼거나 더하므로, 행이 있으면 행이 곧 그 박람회의 목록이다.
-- code: 기본 유형은 Occupation 이름, 운영자가 더한 유형은 이름 그대로. 참가자의 occupation 컬럼(VARCHAR(30))에 이 값이 저장된다.
CREATE TABLE tb_expo_participant_type
(
    id      BIGSERIAL PRIMARY KEY,
    expo_id VARCHAR(36) NOT NULL,
    code    VARCHAR(30) NOT NULL,
    name    VARCHAR(30) NOT NULL,
    CONSTRAINT uk_expo_participant_type_code UNIQUE (expo_id, code),
    CONSTRAINT uk_expo_participant_type_name UNIQUE (expo_id, name)
);

CREATE TRIGGER trg_expo_participant_type_expo_deletion_guard_insert
    BEFORE INSERT
    ON tb_expo_participant_type
    FOR EACH ROW
EXECUTE FUNCTION reject_participant_of_deleted_expo();
