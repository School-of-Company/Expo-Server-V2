import { Column, CreateDateColumn, Entity, PrimaryColumn } from 'typeorm';
import type { DynamicSurveyQuestion } from '../dynamic-survey-question.js';

/**
 * 설문 문항 배열의 버전 이력(#36). 문항 배열이 바뀔 때마다 그때의 설문 버전과 배열을 한 행으로 남기고 고치지 않는다.
 * 옛 답변의 문항 id가 어느 버전의 어떤 문항이었는지 되찾는 데 쓴다.
 *
 * 설문이나 박람회를 지워도 이력은 지우지 않는다. 그래서 `survey`에 FK를 걸지 않고 식별 값을 그대로 담는다.
 */
@Entity('survey_question_history')
export class SurveyQuestionHistoryEntity {
  /** {@link SurveyEntity}의 id. 설문을 지워도 이력이 남도록 FK 없이 값으로만 보관한다. */
  @PrimaryColumn({
    type: 'uuid',
    primaryKeyConstraintName: 'PK_survey_question_history',
  })
  surveyId: string;

  /** 이 문항 배열의 설문 버전({@link SurveyEntity.version}). */
  @PrimaryColumn({
    type: 'int',
    primaryKeyConstraintName: 'PK_survey_question_history',
  })
  version: number;

  /** 박람회(expo) 서비스가 소유한 리소스 — 서비스별 DB 분리 원칙에 따라 FK 없이 값으로만 보관한다. */
  @Column({ type: 'uuid' })
  expoId: string;

  /** 그 버전의 `survey.questions`를 그대로 옮긴 배열. */
  @Column({ type: 'jsonb' })
  questions: DynamicSurveyQuestion[];

  @CreateDateColumn({ type: 'timestamptz' })
  createdAt: Date;
}
