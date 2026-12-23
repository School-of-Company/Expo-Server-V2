import { Global, Module } from '@nestjs/common';
import { AdminChangeNotifyInterceptor } from './admin-change-notify.js';
import { DiscordWebhookClient } from './discord-webhook.client.js';

@Global()
@Module({
  providers: [DiscordWebhookClient, AdminChangeNotifyInterceptor],
  exports: [DiscordWebhookClient, AdminChangeNotifyInterceptor],
})
export class NotificationModule {}
