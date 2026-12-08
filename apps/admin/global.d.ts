import type { routing } from "@/i18n/routing";
import type messages from "./messages/en.json";

// Typed keys: tsc fails on a t("…") key that messages/en.json lacks (lib/messages.test.ts keeps vi in step).
declare module "next-intl" {
  interface AppConfig {
    Locale: (typeof routing.locales)[number];
    Messages: typeof messages;
  }
}
