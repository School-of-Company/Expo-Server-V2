import { describe, expect, it, vi } from 'vitest';
import { DynamicFormFieldType } from '../common/enums/dynamic-form-field-type.enum.js';
import type {
  DynamicFormField,
  NewDynamicFormField,
} from './dynamic-form-field.js';
import { DynamicFormType } from './entities/dynamic-form-type.enum.js';
import { FormFieldHistoryEntity } from './entities/form-field-history.entity.js';
import { FormEntity } from './entities/form.entity.js';
import { FormStore } from './form.store.js';

const expoId = '11111111-1111-1111-1111-111111111111';

function field(title: string, requiredStatus = true): NewDynamicFormField {
  return {
    title,
    formType: DynamicFormFieldType.SENTENCE,
    requiredStatus,
    jsonData: {},
    otherJson: null,
    dynamicFormType: DynamicFormType.DEFAULT,
  };
}

/** 잠근 뒤 읽는 폼은 버전 3이고 `current` 필드를 가진다. 새 필드 id는 100부터 받는다. */
function setup(current: DynamicFormField[] = []) {
  const manager = {
    query: vi.fn(async (_sql: string, [count]: [number]) =>
      Array.from({ length: count }, (_, index) => ({ id: String(100 + index) })),
    ),
    findOne: vi.fn().mockResolvedValue({
      id: 'form-1',
      version: 3,
      occupationOpenAt: null,
      dynamicForms: current,
    }),
    save: vi.fn(async (_entity: unknown, form: FormEntity) =>
      Object.assign(form, { id: 'form-1', version: form.version ?? 1 }),
    ),
    increment: vi.fn(),
    insert: vi.fn(),
  };
  const dataSource = {
    transaction: vi.fn((work: (m: typeof manager) => unknown) => work(manager)),
  };
  const store = new FormStore({} as never, dataSource as never, {
    lockAndAssertNotDeleted: vi.fn(),
  } as never);

  return { manager, store };
}

const loadedForm = () =>
  Object.assign(new FormEntity(), { id: 'form-1', expoId, version: 2 });

describe('FormStore 필드 이력', () => {
  it('새 폼은 첫 버전의 필드 배열을 이력에 남긴다', async () => {
    const { manager, store } = setup();

    await store.save(Object.assign(new FormEntity(), { expoId }), [
      field('이름'),
    ]);

    expect(manager.insert).toHaveBeenCalledWith(FormFieldHistoryEntity, {
      formId: 'form-1',
      version: 1,
      expoId,
      fields: [{ ...field('이름'), id: 100 }],
    });
  });

  it('필드 배열이 바뀌면 올린 버전으로 새 배열을 이력에 남긴다', async () => {
    // 제목이 같아 id는 그대로지만 필수 여부가 바뀌었다.
    const { manager, store } = setup([{ ...field('이름'), id: 7 }]);

    await store.updateWithFields(loadedForm(), [field('이름', false)]);

    expect(manager.insert).toHaveBeenCalledWith(FormFieldHistoryEntity, {
      formId: 'form-1',
      version: 4,
      expoId,
      fields: [{ ...field('이름', false), id: 7 }],
    });
  });

  it('필드 배열이 그대로면 버전만 올리고 이력은 남기지 않는다', async () => {
    const { manager, store } = setup([{ ...field('이름'), id: 7 }]);

    await store.updateWithFields(loadedForm(), [field('이름')]);

    expect(manager.increment).toHaveBeenCalledWith(
      FormEntity,
      { id: 'form-1' },
      'version',
      1,
    );
    expect(manager.insert).not.toHaveBeenCalled();
  });
});
