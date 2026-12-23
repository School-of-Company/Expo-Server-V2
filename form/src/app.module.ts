import { Module } from '@nestjs/common';
import { ConditionalModule, ConfigModule, ConfigService } from '@nestjs/config';
import { APP_FILTER } from '@nestjs/core';
import { ScheduleModule } from '@nestjs/schedule';
import { EurekaModule } from '@school-of-company/nestjs-eureka';
import { AppController } from './app.controller.js';
import { AppService } from './app.service.js';
import { DomainExceptionFilter } from './common/exceptions/domain-exception.filter.js';
import { UnhandledExceptionFilter } from './common/exceptions/unhandled-exception.filter.js';
import { NotificationModule } from './common/notification/notification.module.js';
import { DatabaseModule } from './database/database.module.js';
import {
  buildEurekaOptions,
  EUREKA_SERVICE_URL_ENV,
} from './eureka/eureka-options.js';
import { ExpoModule } from './expo/expo.module.js';
import { ExpoChangedConsumerModule } from './expo-projection/expo-changed-consumer.module.js';
import {
  EXPO_PROJECTION_ENABLED_KEY,
  isExpoProjectionEnabled,
} from './expo-projection/expo-projection.config.js';
import { HealthController } from './health/health.controller.js';
import { FormModule } from './form/form.module.js';
import { MetricsModule } from './metrics/metrics.module.js';
import { getMetricsRuntime } from './metrics/metrics-runtime.js';
import { KafkaModule } from './kafka/kafka.module.js';
import { SurveyModule } from './survey/survey.module.js';

@Module({
  imports: [
    ConfigModule.forRoot({ isGlobal: true }),
    NotificationModule,
    ScheduleModule.forRoot(),
    ConditionalModule.registerWhen(
      EurekaModule.forRootAsync({
        imports: [ConfigModule],
        inject: [ConfigService],
        useFactory: (config: ConfigService) =>
          buildEurekaOptions(
            {
              serviceUrl: config.getOrThrow<string>(EUREKA_SERVICE_URL_ENV),
              hostName: config.get<string>('INSTANCE_HOSTNAME'),
              ipAddr: config.get<string>('INSTANCE_IP_ADDR'),
              port: config.get<string>('PORT'),
            },
            getMetricsRuntime()?.bind,
          ),
      }),
      (env) => (env[EUREKA_SERVICE_URL_ENV] ?? '') !== '',
    ),
    KafkaModule,
    DatabaseModule,
    MetricsModule,
    FormModule,
    SurveyModule,
    ExpoModule,
    ConditionalModule.registerWhen(ExpoChangedConsumerModule, (env) =>
      isExpoProjectionEnabled(env[EXPO_PROJECTION_ENABLED_KEY]),
    ),
  ],
  controllers: [AppController, HealthController],
  providers: [
    AppService,
    { provide: APP_FILTER, useClass: DomainExceptionFilter },
    // Nest는 나중에 등록한 전역 필터를 먼저 고른다. 모든 예외가 이 필터를 거쳐 로그로 남게 마지막에 둔다.
    { provide: APP_FILTER, useClass: UnhandledExceptionFilter },
  ],
})
export class AppModule {}
