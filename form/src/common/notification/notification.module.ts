import { Global, Module } from '@nestjs/common';
import { APP_INTERCEPTOR } from '@nestjs/core';
import { AdminChangeNotifyInterceptor } from './admin-change-notify.js';
import { DiscordWebhookClient } from './discord-webhook.client.js';

@Global()
@Module({
  providers: [
    DiscordWebhookClient,
    { provide: APP_INTERCEPTOR, useClass: AdminChangeNotifyInterceptor },
  ],
  exports: [DiscordWebhookClient],
})
export class NotificationModule {}
