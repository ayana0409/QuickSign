import type viCommon from "@/locales/vi/common.json";
import type viAuth from "@/locales/vi/auth.json";
import type viErrors from "@/locales/vi/errors.json";
import type viVerify from "@/locales/vi/verify.json";
import type viDashboard from "@/locales/vi/dashboard.json";
import type viAdmin from "@/locales/vi/admin.json";

export type Locale = "vi" | "en";

export interface TranslationDictionary {
  common: typeof viCommon;
  auth: typeof viAuth;
  errors: typeof viErrors;
  verify: typeof viVerify;
  dashboard: typeof viDashboard;
  admin: typeof viAdmin;
}
