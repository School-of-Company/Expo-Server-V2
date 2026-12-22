import { Module } from '@nestjs/common';
import { MetricsModule } from '../metrics/metrics.module';
import { ExpoChangedConsumer } from './expo-changed.consumer';
import { ExpoProjectionService } from './expo-projection.service';
import { ExpoProjectionStore } from './expo-projection.store';
import { ExpoReadProvider } from './expo-read.provider';

@Module({
  imports: [MetricsModule],
  providers: [
    ExpoProjectionStore,
    ExpoProjectionService,
    ExpoChangedConsumer,
    ExpoReadProvider,
  ],
  exports: [ExpoReadProvider],
})
export class ExpoProjectionModule {}
