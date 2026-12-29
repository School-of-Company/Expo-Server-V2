import { MigrationInterface, QueryRunner } from 'typeorm';

/**
 * 폼 필드·설문 문항 배열의 버전 이력(#36). 이력 테이블 `form_field_history`·`survey_question_history`를 만들고, 설문에
 * 문항 버전 `version`을 더한다. 기존 폼·설문은 지금 버전의 배열을 첫 이력으로 백필한다. 그 전 버전의 배열은 남아 있지
 * 않아 되살릴 수 없다.
 *
 * 이력은 폼·설문·박람회를 지워도 남겨야 해서 부모 테이블에 FK를 걸지 않는다.
 */
export class AddFieldHistory1793200000000 implements MigrationInterface {
  name = 'AddFieldHistory1793200000000';

  public async up(queryRunner: QueryRunner): Promise<void> {
    await queryRunner.query(
      `CREATE TABLE "form_field_history" ("form_id" uuid NOT NULL, "version" integer NOT NULL, "expo_id" uuid NOT NULL, "fields" jsonb NOT NULL, "created_at" TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT now(), CONSTRAINT "PK_form_field_history" PRIMARY KEY ("form_id", "version"))`,
    );
    await queryRunner.query(
      `INSERT INTO "form_field_history" ("form_id", "version", "expo_id", "fields") SELECT "id", "version", "expo_id", "fields" FROM "form"`,
    );

    await queryRunner.query(
      `ALTER TABLE "survey" ADD "version" integer NOT NULL DEFAULT '1'`,
    );
    await queryRunner.query(
      `CREATE TABLE "survey_question_history" ("survey_id" uuid NOT NULL, "version" integer NOT NULL, "expo_id" uuid NOT NULL, "questions" jsonb NOT NULL, "created_at" TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT now(), CONSTRAINT "PK_survey_question_history" PRIMARY KEY ("survey_id", "version"))`,
    );
    await queryRunner.query(
      `INSERT INTO "survey_question_history" ("survey_id", "version", "expo_id", "questions") SELECT "id", "version", "expo_id", "questions" FROM "survey"`,
    );
  }

  public async down(queryRunner: QueryRunner): Promise<void> {
    await queryRunner.query(`DROP TABLE "survey_question_history"`);
    await queryRunner.query(`ALTER TABLE "survey" DROP COLUMN "version"`);
    await queryRunner.query(`DROP TABLE "form_field_history"`);
  }
}
