# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FE-GUARD: CHẾ ĐỘ BẢO TRÌ (`MAINTAIN_MODE`) & KHUNG GIỜ HOẠT ĐỘNG (`STARTUP`–`SHUTDOWN`) — ĐẢM BẢO 0 REQUEST KHI NGHỈ/BẢO TRÌ

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-30-FE-OPERATING-HOURS-AND-MAINTENANCE`
* **File Kế Hoạch:** `docs/plans/active/2026-11-30-fe-operating-hours-and-maintenance-guard.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã triển khai và kiểm thử thành công)*
* **Mức Độ Ưu Tiên:** `HIGH` (Kiểm soát vận hành nội bộ, tiết kiệm tài nguyên ngoài giờ và ngăn tuyệt đối mọi request khi hệ thống nghỉ/bảo trì)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/web/` — `src/lib/operating-schedule.ts` (mới), `src/components/providers/app-guard.tsx` (mới), `src/app/layout.tsx`, `src/services/http/dotnetHttpClient.ts`, `src/services/http/goCryptoHttpClient.ts`, `src/app/api/auth/login/route.ts`, `src/app/api/auth/refresh/route.ts`, `src/locales/{vi,en}/common.json`, `src/locales/{vi,en}/errors.json`, `.env.example`, và unit tests (`tests/operating-schedule.test.ts`, `tests/app-guard-http.test.ts`).
  - `docs/` — Cập nhật `docs/error_codes.md` bổ sung `SYSTEM_MAINTENANCE` và `SYSTEM_OFF_HOURS`.

---

## 2. Phân Tích Vấn Đề & Thiết Kế Kiến Trúc (Tham Chiếu `QuickTest` FE & Nâng Cấp Cho `QuickSign`)

### 2.1. Bài học tham chiếu từ `QuickTest` FE (`AppGuard.tsx`) và các điểm cải tiến cho `QuickSign`
* **Kế thừa từ `QuickTest`:**
  - Dùng 3 biến môi trường `MAINTAIN_MODE` (`true`/`false`/`1`), `STARTUP` (`HH:mm`, VD `08:00`), `SHUTDOWN` (`HH:mm`, VD `23:00`).
  - Hỗ trợ cả khung giờ trong ngày (`08:00` $\rightarrow$ `23:00`) lẫn khung giờ qua đêm (`22:00` $\rightarrow$ `06:00`); nếu không cấu hình hoặc sai định dạng thì mặc định chạy 24/7.
  - Đối chiếu theo múi giờ cố định `Asia/Ho_Chi_Minh` (`UTC+7`), tick mỗi 1 giây và cảnh báo trước giờ đóng cửa `<= 30` phút.
* **Cải tiến khắc phục nhược điểm của `QuickTest` cho phù hợp với `QuickSign`:**
  1. **Đọc biến môi trường Runtime trên Server Component thay vì inline lúc build (`next.config.ts`):** `RootLayout` (`force-dynamic`) đọc thẳng `process.env.MAINTAIN_MODE`, `STARTUP`, `SHUTDOWN` (fallback `NEXT_PUBLIC_*`) và truyền xuống `AppGuard` cùng `serverNowMs = Date.now()` $\rightarrow$ **đổi `.env` trong Docker không cần build lại**, **không phát sinh thêm API call**, và **chống user chỉnh đồng hồ máy tính** thông qua `clockOffsetMs = serverNowMs - clientMountMs`.
  2. **Chống Hydration Mismatch & Zero-Flash:** Render ngay trạng thái dựa trên `serverNowMs` ngay ở lượt SSR + Hydration đầu tiên (không nháy màn hình loading hay để lộ children khi đang bảo trì/nghỉ).
  3. **Bảo đảm tuyệt đối 0 request ở mọi tầng (Defense-in-Depth):**
     - **Tầng 1 (`RootLayout` + `AppGuard`):** Đặt `AppGuard` bên trong `LanguageProvider` (thuần state + JSON bundle, 0 request) và **phía trên `AuthProvider`** trên toàn bộ mọi route (bao gồm `/login`, `/verify`, `/overview`, `/admin`). Khi đang bảo trì/nghỉ, `AppGuard` không render `{children}` $\rightarrow$ `AuthProvider` không mount, `bootstrapSession()` và proactive refresh timer không bao giờ chạy.
     - **Tầng 2 (`dotnetHttpClient` & `goCryptoHttpClient`):** Đồng bộ cấu hình runtime vào `operating-schedule` store và gọi `assertSystemOperating()` trước mọi `fetch()` (kể cả `refreshAccessTokenSingleFlight`). Nếu đang nghỉ/bảo trì (ví dụ tab mở sẵn vừa bước qua giây `SHUTDOWN`), client từ chối nội bộ ngay với `ApiClientError` (`SYSTEM_MAINTENANCE` hoặc `SYSTEM_OFF_HOURS`), không gửi gói tin nào ra mạng.
     - **Tầng 3 (BFF `/api/auth/login`, `/api/auth/refresh`):** Kiểm tra `evaluateOperatingStatus(readServerOperatingConfig(), Date.now())` ở đầu handler; nếu đang nghỉ/bảo trì thì trả `503` JSON ngay lập tức, không gọi sang `.NET`. (`/api/auth/logout` vẫn cho phép xóa cookie cục bộ vì không gọi backend).
  4. **Tuân thủ Design System & i18n của `QuickSign` (`AGENT.md`):**
     - Không cài thêm `react-hot-toast`. Thay vào đó dùng Banner cảnh báo mỏng màu Amber có nút đóng tạm khi còn `<= 30` phút trước `SHUTDOWN`.
     - Màn hình Bảo trì & Ngoài giờ dùng `DoubleBezelCard`, Phosphor Icons (`Wrench`, `Moon`, `Clock`, `SunMedium`), hỗ trợ chuyển đổi `vi`/`en` qua `LanguageSwitcher` tại chỗ (0 request), responsive mobile-first ($320\text{px}$–$430\text{px}$).

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Schedule Core & Guard Store | `[NEW]` | `src/web/src/lib/operating-schedule.ts` | Hàm `readServerOperatingConfig()`, `parseTimeToMinutes()` (ràng buộc chặt `0..23` & `0..59`), `getVietnamTimeComponents()`, `evaluateOperatingStatus()`, runtime store (`setRuntimeScheduleState`, `assertSystemOperating`) |
| UI Guard Component | `[NEW]` | `src/web/src/components/providers/app-guard.tsx` | Client Component bọc trên `AuthProvider`, hiển thị `MaintenanceView` / `OffHoursView` (Double-Bezel, `vi`/`en`, đồng hồ UTC+7 live) và Banner cảnh báo `<= 30` phút trước `SHUTDOWN` |
| Root Layout | `[MODIFY]` | `src/web/src/app/layout.tsx` | Bật `export const dynamic = "force-dynamic"`, đọc `readServerOperatingConfig()` & `Date.now()`, bọc `<AppGuard>` bên trong `<LanguageProvider>` và phía trên `<AuthProvider>` |
| HTTP Clients | `[MODIFY]` | `src/web/src/services/http/dotnetHttpClient.ts`, `src/web/src/services/http/goCryptoHttpClient.ts` | Gọi `assertSystemOperating()` trước mọi `fetch()` (bao gồm `refreshAccessTokenSingleFlight`, `request`, `requestPublic`, `requestAuthenticated`) |
| Next.js Auth BFF Routes | `[MODIFY]` | `src/web/src/app/api/auth/login/route.ts`, `src/web/src/app/api/auth/refresh/route.ts` | Chặn sớm trả `503` (`SYSTEM_MAINTENANCE` / `SYSTEM_OFF_HOURS`) trước khi gọi upstream `.NET` |
| Locales & Error Registry | `[MODIFY]` | `docs/error_codes.md`, `src/web/src/locales/{vi,en}/common.json`, `src/web/src/locales/{vi,en}/errors.json`, `src/web/.env.example` | Thêm từ điển `vi`/`en` cho màn hình Bảo trì, Ngoài giờ, Banner nhắc 30 phút; đăng ký 2 mã lỗi mới; thêm `MAINTAIN_MODE`, `STARTUP`, `SHUTDOWN` mẫu vào `.env.example` |
| Unit Tests | `[NEW]` | `src/web/tests/operating-schedule.test.ts`, `src/web/tests/app-guard-http.test.ts` | Test mọi kịch bản khung giờ (trong ngày, qua đêm, biên phút đóng/mở, sai format, priority `MAINTAIN_MODE > OFF_HOURS`), `serverNowMs` offset, và xác nhận `fetch` bị gọi `0` lần trên HTTP clients khi đang nghỉ/bảo trì |

---

## 4. Error Codes Impact

Cập nhật bảng tại `docs/error_codes.md` và `src/web/src/locales/{vi,en}/errors.json`:

| Error Code | HTTP Status | Origin Service | Technical Description | Vietnamese UI Message (`vi`) | English UI Message (`en`) |
| :--- | :---: | :---: | :--- | :--- | :--- |
| `SYSTEM_MAINTENANCE` | `503` | `Web` | Frontend maintenance mode (`MAINTAIN_MODE=true`) blocked request dispatch | Hệ thống đang bảo trì để nâng cấp dịch vụ. Vui lòng quay lại sau ít phút. | The system is currently undergoing maintenance. Please check back shortly. |
| `SYSTEM_OFF_HOURS` | `503` | `Web` | Current time in UTC+7 is outside `STARTUP`–`SHUTDOWN` operating window | Hệ thống hiện đang ngoài khung giờ hoạt động. Vui lòng quay lại vào giờ mở cửa. | The system is currently outside operating hours. Please return during service hours. |

---

## 5. Performance & Background Offloading
* Đánh giá trạng thái thực hiện thuần trên RAM (chỉ 1 `setInterval` 1000ms khi tab đang mở), hoàn toàn **không phát sinh HTTP request** lúc bảo trì/ngoài giờ, không cài thêm thư viện ngoài.
* `RootLayout` dùng `force-dynamic` chỉ đọc `process.env` + `Date.now()` (tốn < 0.1ms) để không bị cache HTML tĩnh trạng thái cũ trên server.

---

## 6. Execution Checklist
- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Core Logic & Error Codes):** Tạo `src/web/src/lib/operating-schedule.ts`; cập nhật `docs/error_codes.md` và `src/web/src/locales/{vi,en}/errors.json`, `common.json`, `.env.example`.
- [x] **Bước 2 (AppGuard UI & RootLayout):** Tạo `src/web/src/components/providers/app-guard.tsx` (Double-Bezel `MaintenanceView`, `OffHoursView`, `ShutdownWarningBanner`, `LanguageSwitcher`); cập nhật `src/web/src/app/layout.tsx`.
- [x] **Bước 3 (HTTP & BFF Request Guards):** Tích hợp `assertSystemOperating()` vào `dotnetHttpClient.ts`, `goCryptoHttpClient.ts`, và guard runtime vào `/api/auth/login` + `/api/auth/refresh`.
- [x] **Bước 4 (Testing & Pre-Handover Verification):** Viết unit tests (`operating-schedule.test.ts`, `app-guard-http.test.ts`); chạy `npm run lint`, `npx tsc --noEmit`, `npm run test`, `npm run build`.
- [x] **Bước 5 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | `MAINTAIN_MODE=false`, `STARTUP=08:00`, `SHUTDOWN=23:00`, giờ UTC+7 là `10:00` | `evaluateOperatingStatus` trả `OPEN` (`isBlocked: false`), render bình thường, `remainingMinutes: 780` |
| **Happy Path (Banner)** | Giờ UTC+7 là `22:45` (còn `15` phút đến `23:00`) | `OPEN`, `remainingMinutes: 15`, hiển thị Banner cảnh báo còn 15 phút trước giờ nghỉ |
| **Edge / Boundary** | Biên chính xác `08:00:00` (`OPEN`) vs `23:00:00` (`OFF_HOURS`); khung giờ qua đêm `22:00`–`06:00` lúc `01:30` (`OPEN`) vs `07:00` (`OFF_HOURS`) | Khớp chính xác quy tắc `[STARTUP, SHUTDOWN)` |
| **Edge / Boundary** | `STARTUP`/`SHUTDOWN` để trống, sai format (`25:99`), hoặc `STARTUP == SHUTDOWN` | Hệ thống coi như chưa cấu hình lịch nghỉ (`OPEN` 24/7, không khóa nhầm) |
| **Edge / Boundary** | Client chỉnh đồng hồ máy tính sai lệch +5 tiếng so với `serverNowMs` từ SSR | `AppGuard` bù `clockOffsetMs`, vẫn đối chiếu đúng giờ chuẩn máy chủ |
| **Security / Zero-Request** | `MAINTAIN_MODE=true` hoặc đang `OFF_HOURS`: gọi `dotnetHttpClient`, `goCryptoHttpClient`, `refreshAccessTokenSingleFlight`, hoặc `/api/auth/login` & `/api/auth/refresh` | `fetch` tới backend được gọi **`0` lần**; HTTP client ném `ApiClientError(SYSTEM_MAINTENANCE / SYSTEM_OFF_HOURS, 503)`, BFF trả `503` ngay lập tức |
