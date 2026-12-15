-- 박람회 변경 이벤트의 `expo.features`를 키별 실효 값(`effectiveEnabled`) 객체로 둔다. 예: {"PRE_REGISTRATION": true}.
-- features가 없는 옛 이벤트로 만든 행과 tombstone은 NULL이고, 그때 기능 검사는 Expo를 부른다.
ALTER TABLE tb_expo_projection
    ADD COLUMN features JSONB;
