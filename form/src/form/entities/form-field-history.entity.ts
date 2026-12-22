import { Column, CreateDateColumn, Entity, PrimaryColumn } from 'typeorm';
import type { DynamicFormField } from '../dynamic-form-field.js';

/**
 * 폼 입력 필드 배열의 버전 이력(#36). 필드 배열이 바뀔 때마다 그때의 폼 버전과 배열을 한 행으로 남기고 고치지 않는다.
 * 옛 답변이나 다른 서비스가 저장해 둔 문항 id가 어느 버전의 어떤 필드였는지 되찾는 데 쓴다.
 *
 * 폼 정보만 고친 수정은 버전이 올라도 행을 남기지 않는다. 그래서 버전 v의 필드는 v 이하에서 가장 큰 버전의 행이다.
 * 폼이나 박람회를 지워도 이력은 지우지 않는다. 그래서 `form`에 FK를 걸지 않고 식별 값을 그대로 담는다.
 */
@Entity('form_field_history')
export class FormFieldHistoryEntity {
  /** {@link FormEntity}의 id. 폼을 지워도 이력이 남도록 FK 없이 값으로만 보관한다. */
  @PrimaryColumn({
    type: 'uuid',
    primaryKeyConstraintName: 'PK_form_field_history',
  })
  formId: string;

  /** 이 필드 배열이 쓰이기 시작한 폼 버전({@link FormEntity.version}). */
  @PrimaryColumn({
    type: 'int',
    primaryKeyConstraintName: 'PK_form_field_history',
  })
  version: number;

  /** 박람회(expo) 서비스가 소유한 리소스 — 서비스별 DB 분리 원칙에 따라 FK 없이 값으로만 보관한다. */
  @Column({ type: 'uuid' })
  expoId: string;

  /** 그 버전의 `form.fields`를 그대로 옮긴 배열. */
  @Column({ type: 'jsonb' })
  fields: DynamicFormField[];

  @CreateDateColumn({ type: 'timestamptz' })
  createdAt: Date;
}
