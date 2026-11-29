# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-12: BẢO ĐẢM CỜ `Secure` CHO AUTH COOKIE SAU REVERSE PROXY & ĐỒNG BỘ GIỚI HẠN FILE PDF 25 MB (NEXT.JS WEB)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-12-WEB-COOKIE-SECURE-AND-PDF-LIMIT`
* **File Kế Hoạch:** `docs/plans/active/2026-11-28-fix-12-web-secure-cookies-and-pdf-limit-sync.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã triển khai và kiểm thử thành công)*
* **Mức Độ Ưu Tiên:** `HIGH` (Bảo vệ refresh token cookie trên Production & đồng bộ trải nghiệm ký/xác thực file PDF 25 MB)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/web/` — `src/app/api/auth/_cookie-store.ts`, `login/route.ts`, `refresh/route.ts`, `logout/route.ts`, `src/features/verification/utils/file-guard.ts`, `src/locales/{vi,en}/*.json` (nếu có chuỗi hiển thị 20 MB), `tests/file-guard.test.ts`, và thêm `tests/cookie-store.test.ts`.
  - `docs/` — Đồng bộ ngưỡng $\le 25\text{MB}$ tại mục 8.1 & 8.3 trong `docs/quicksign_api_specification.md`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Cookie xác thực bị mất cờ `Secure` khi chạy sau Reverse Proxy:**
   * Cả 3 route `login`, `refresh`, `logout` đang tính `const isSecure = request.nextUrl.protocol === "https:";`. Khi triển khai sau Traefik hoặc Cloudflare Tunnel (chấm dứt TLS ở proxy và forward HTTP nội bộ về container Next.js), `request.nextUrl.protocol` là `"http:"` $\rightarrow$ `qs_refresh_token` và `qs_access_session` bị đặt `Secure: false`.
   * **Giải pháp:**
     - Tạo hàm tập trung `resolveCookieSecureFlag(request: NextRequest): boolean` trong `_cookie-store.ts`:
       1. Nếu biến môi trường `COOKIE_SECURE` được cấu hình tường minh (`"true"` / `"false"`), ưu tiên giá trị này (phục vụ môi trường test nội bộ không HTTPS nếu cần).
       2. Kiểm tra header `x-forwarded-proto` (lấy phần tử đầu tiên khi có danh sách phân tách dấu phẩy, so sánh không phân biệt hoa/thường `=== "https"`).
       3. Kiểm tra `request.nextUrl.protocol === "https:"`.
       4. Fallback `process.env.NODE_ENV === "production"`.
     - Thay thế toàn bộ 3 route (`login`, `refresh`, `logout`) sang dùng `resolveCookieSecureFlag(request)`.
2. **Lệch giới hạn kích thước PDF giữa Frontend (20 MB) và Backend (25 MB):**
   * *(Ghi chú đối chiếu: Phần quét `%PDF-` trong 1024 byte đầu theo ISO 32000-1 đã được triển khai sẵn trong `file-guard.ts` và có unit test UTF-8 BOM).*
   * Tuy nhiên `MAX_VERIFY_FILE_BYTES` vẫn đang là `20 * 1024 * 1024` (dùng chung cho cả màn hình Verify và SigningStudio), gây chặn sai các file PDF hợp lệ nặng 21–25 MB đã ký qua Go API.
   * **Giải pháp:**
     - Cập nhật `MAX_VERIFY_FILE_BYTES = 25 * 1024 * 1024` (25 MB), đồng bộ với `http.MaxBytesReader` 25 MB của Go Crypto Engine (Plan `fix-9`).
     - Rà soát các file i18n (`src/locales/vi/*.json`, `src/locales/en/*.json`) cập nhật các chuỗi văn bản đang hiển thị "20 MB" sang "25 MB".
     - Cập nhật `docs/quicksign_api_specification.md` đồng nhất $\le 25\text{MB}$.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Auth Cookie Helper | `[MODIFY]` | `src/web/src/app/api/auth/_cookie-store.ts` | Thêm `resolveCookieSecureFlag(request: NextRequest): boolean` |
| Auth Route Handlers | `[MODIFY]` | `src/web/src/app/api/auth/login/route.ts`, `refresh/route.ts`, `logout/route.ts` | Dùng `resolveCookieSecureFlag(request)` thay cho `request.nextUrl.protocol === "https:"` |
| File Guard & i18n | `[MODIFY]` | `src/web/src/features/verification/utils/file-guard.ts`, `src/locales/{vi,en}/verify.json`, `dashboard.json` | Đổi `MAX_VERIFY_FILE_BYTES` sang `25 * 1024 * 1024` và cập nhật nhãn hiển thị dung lượng |
| Unit Tests & Docs | `[NEW]` / `[MODIFY]` | `src/web/tests/cookie-store.test.ts`, `src/web/tests/file-guard.test.ts`, `docs/quicksign_api_specification.md` | Test `resolveCookieSecureFlag` (behind proxy, HTTPS trực tiếp, production fallback, local HTTP dev); cập nhật test giới hạn 25 MB |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Giữ nguyên `FileGuardErrorKey` (`FILE_EMPTY`, `FILE_TOO_LARGE`, `NOT_A_PDF`).

---

## 5. Performance & Background Offloading
* `validatePdfFile` vẫn chỉ đọc duy nhất 1024 byte đầu (`file.slice(0, 1024)`) qua `ArrayBuffer`, không tải toàn bộ file 25 MB vào RAM trình duyệt khi kiểm tra định dạng.

---

## 6. Execution Checklist
- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Cookie Security):** Thêm `resolveCookieSecureFlag` vào `_cookie-store.ts` và áp dụng cho `login`, `refresh`, `logout`.
- [x] **Bước 2 (PDF Size Sync):** Cập nhật `MAX_VERIFY_FILE_BYTES` sang 25 MB trong `file-guard.ts`, rà soát và đồng bộ chuỗi i18n (`vi`/`en`) & `docs/quicksign_api_specification.md`.
- [x] **Bước 3 (Testing):** Viết/cập nhật unit tests; chạy `npx tsc --noEmit`, `npm run test`, `npm run build` (lưu ý `npm run lint` thiếu `eslint.config.js` trên ESLint 9).
- [x] **Bước 4 (Handover):** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Request có `x-forwarded-proto: https` tới Next.js chạy `http://localhost:3000` | `resolveCookieSecureFlag` trả `true`; cookie được gắn cờ `Secure` |
| **Edge / Boundary** | Request có `x-forwarded-proto: https, http` (multi-hop proxy) | Lấy hop đầu tiên (`https`) $\rightarrow$ trả `true` |
| **Edge / Boundary** | Local dev `http://localhost:3000` không có `x-forwarded-proto` và `NODE_ENV=development` | Trả `false` để hoạt động bình thường trên localhost |
| **Edge / Boundary** | File PDF hợp lệ kích thước 22 MB (hoặc đúng 25 MB) có UTF-8 BOM đầu file | `validatePdfFile` trả `null` (chấp nhận); file 25 MB + 1 byte trả `FILE_TOO_LARGE` |
| **Security / Failure** | Môi trường `NODE_ENV=production` không gửi `x-forwarded-proto` | Mặc định trả `true` (fail-safe bảo vệ cookie) trừ khi `COOKIE_SECURE=false` |
