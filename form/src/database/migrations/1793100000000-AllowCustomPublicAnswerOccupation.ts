import { MigrationInterface, QueryRunner } from 'typeorm';

/**
 * 공개 설문 응답의 직업이 운영자가 박람회마다 더한 참가자 유형(바이어 등)도 받도록 enum을 문자열(최대 30자)로 바꾼다.
 * 기존 값은 enum 이름 그대로 옮겨진다.
 *
 * 되돌리기는 기본 유형이 아닌 값이 하나라도 저장돼 있으면 형 변환에서 실패한다. 그 행을 먼저 정리해야 한다.
 */
export class AllowCustomPublicAnswerOccupation1793100000000 implements MigrationInterface {
  name = 'AllowCustomPublicAnswerOccupation1793100000000';

  public async up(queryRunner: QueryRunner): Promise<void> {
    await queryRunner.query(
      `ALTER TABLE "survey_public_answer" ALTER COLUMN "occupation" TYPE character varying(30) USING "occupation"::"text"`,
    );
    await queryRunner.query(
      `DROP TYPE "public"."survey_public_answer_occupation_enum"`,
    );
  }

  public async down(queryRunner: QueryRunner): Promise<void> {
    await queryRunner.query(
      `CREATE TYPE "public"."survey_public_answer_occupation_enum" AS ENUM('KINDERGARTEN_STUDENT', 'ELEMENTARY_STUDENT', 'MIDDLE_SCHOOL_STUDENT', 'HIGH_SCHOOL_STUDENT', 'SCHOOL_STAFF', 'PARENT', 'GENERAL', 'TEACHER', 'PRE_SERVICE_TEACHER')`,
    );
    await queryRunner.query(
      `ALTER TABLE "survey_public_answer" ALTER COLUMN "occupation" TYPE "public"."survey_public_answer_occupation_enum" USING "occupation"::"public"."survey_public_answer_occupation_enum"`,
    );
  }
}
