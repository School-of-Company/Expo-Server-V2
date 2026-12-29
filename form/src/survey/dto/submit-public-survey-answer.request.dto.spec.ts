import { describe, expect, it } from 'vitest';
import { Occupation } from '../../common/enums/occupation.enum.js';
import { submitPublicSurveyAnswerSchema } from './submit-public-survey-answer.request.dto.js';

describe('submitPublicSurveyAnswerSchema', () => {
  const answers = { '1': '좋았습니다' };

  it('답변과 직업을 받는다', () => {
    expect(
      submitPublicSurveyAnswerSchema.safeParse({
        answers,
        occupation: Occupation.MIDDLE_SCHOOL_STUDENT,
      }).success,
    ).toBe(true);
  });

  it('운영자가 더한 참가자 유형을 직업으로 받는다', () => {
    expect(
      submitPublicSurveyAnswerSchema.safeParse({
        answers,
        occupation: '바이어',
      }).success,
    ).toBe(true);
  });

  it.each([
    ['직업이 없으면', { answers }],
    ['직업이 비면', { answers, occupation: '  ' }],
    ['직업이 30자를 넘으면', { answers, occupation: '가'.repeat(31) }],
  ])('%s 거부한다', (_label, body) => {
    expect(submitPublicSurveyAnswerSchema.safeParse(body).success).toBe(false);
  });
});
