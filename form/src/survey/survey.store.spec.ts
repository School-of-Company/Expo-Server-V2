import { describe, expect, it, vi } from 'vitest';
import { DynamicFormFieldType } from '../common/enums/dynamic-form-field-type.enum.js';
import { ParticipationType } from '../common/enums/participation-type.enum.js';
import type {
  DynamicSurveyQuestion,
  NewDynamicSurveyQuestion,
} from './dynamic-survey-question.js';
import { SurveyQuestionHistoryEntity } from './entities/survey-question-history.entity.js';
import { SurveyEntity } from './entities/survey.entity.js';
import { SurveyStore } from './survey.store.js';

const expoId = '11111111-1111-1111-1111-111111111111';

function question(title: string): NewDynamicSurveyQuestion {
  return {
    title,
    formType: DynamicFormFieldType.SENTENCE,
    requiredStatus: true,
    jsonData: {},
    otherJson: null,
  };
}

/** 잠근 뒤 읽는 설문은 버전 2이고 `current` 문항을 가지며 응답이 없다. 새 문항 id는 100부터 받는다. */
function setup(current: DynamicSurveyQuestion[] = []) {
  const manager = {
    query: vi.fn(async (sql: string, params: unknown[]) =>
      sql.includes('nextval')
        ? Array.from({ length: params[0] as number }, (_, index) => ({
            id: String(100 + index),
          }))
        : [{ count: 0 }],
    ),
    findOne: vi.fn().mockResolvedValue({
      id: 'survey-1',
      version: 2,
      dynamicSurveys: current,
    }),
    save: vi.fn(async (_entity: unknown, survey: SurveyEntity) =>
      Object.assign(survey, { id: 'survey-1', version: 1 }),
    ),
    update: vi.fn(),
    insert: vi.fn(),
  };
  const dataSource = {
    transaction: vi.fn((work: (m: typeof manager) => unknown) => work(manager)),
  };
  const store = new SurveyStore({} as never, dataSource as never, {
    lockAndAssertNotDeleted: vi.fn(),
  } as never);

  return { manager, store };
}

const loadedSurvey = () =>
  Object.assign(new SurveyEntity(), {
    id: 'survey-1',
    expoId,
    title: '설문',
    informationText: '안내',
    participationType: ParticipationType.TRAINEE,
  });

describe('SurveyStore 문항 이력', () => {
  it('새 설문은 첫 버전의 문항 배열을 이력에 남긴다', async () => {
    const { manager, store } = setup();

    await store.save(Object.assign(new SurveyEntity(), { expoId }), [
      question('만족도'),
    ]);

    expect(manager.insert).toHaveBeenCalledWith(SurveyQuestionHistoryEntity, {
      surveyId: 'survey-1',
      version: 1,
      expoId,
      questions: [{ ...question('만족도'), id: 100 }],
    });
  });

  it('문항을 바꾸면 버전을 1 올리고 새 문항 배열을 이력에 남긴다', async () => {
    const { manager, store } = setup([{ ...question('만족도'), id: 7 }]);

    await store.updateWithQuestions(loadedSurvey(), [question('재방문 의사')]);

    expect(manager.update.mock.calls[0][2]).toMatchObject({ version: 3 });
    expect(manager.insert).toHaveBeenCalledWith(SurveyQuestionHistoryEntity, {
      surveyId: 'survey-1',
      version: 3,
      expoId,
      questions: [{ ...question('재방문 의사'), id: 100 }],
    });
  });

  it('문항이 그대로면 버전을 올리지 않고 이력도 남기지 않는다', async () => {
    const { manager, store } = setup([{ ...question('만족도'), id: 7 }]);

    await store.updateWithQuestions(loadedSurvey(), [question('만족도')]);

    expect(manager.update.mock.calls[0][2]).not.toHaveProperty('version');
    expect(manager.insert).not.toHaveBeenCalled();
  });
});
