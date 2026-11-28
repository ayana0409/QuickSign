# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## THỰC THI `ApiKey.ExpiresAt` (`API_KEY_EXPIRED`) & CẬP NHẬT BẤT ĐỒNG BỘ `ApiKey.LastUsedAt`

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-4-APIKEY-EXPIRY-AND-LAST-USED`
* **File Kế Hoạch:** `docs/plans/archived/2026-11-27-fix-4-apikey-expiry-and-last-used-at.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành, kiểm thử Go 53/53, .NET 74/74, Next.js 45/45 PASS và lưu trữ)*
* **Mức Độ Ưu Tiên:** `HIGH` (Bảo mật vòng đời khóa tích hợp, độ chính xác KPI & nhật ký sử dụng)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — Thêm `ExpiresAt *time.Time` & `IsExpired(now time.Time) bool` vào `domain.ApiKeyCacheItem`; bổ sung cột `expires_at` trong `PgxDocumentRepository.GetApiKeyBySecretHash`; thêm `UpdateApiKeyLastUsedAt` vào `DocumentRepositoryPort` & `PgxDocumentRepository`; bảo vệ typed-nil receiver trong `RedisAuthCacheAdapter`; chặn API Key hết hạn bằng `401 API_KEY_EXPIRED` tại `AuthMiddleware.RequireAuth` (và bỏ qua ở `OptionalAuth` kèm kiểm tra scope `verify`); triển khai **Bounded Async Worker** có khóa đồng bộ chống race & throttle 60 giây cập nhật `api_keys.last_used_at` kèm `authMiddleware.Close()` khi graceful shutdown.
  - `src/management/` — Bổ sung trường `expiresAt` vào JSON cache Redis trong `ApiKeyAppService.CreateApiKeyAsync`; chặn tạo khóa có `ExpiresAt` ở quá khứ tại `CreateApiKeyRequestValidator`; loại trừ khóa đã quá hạn trong `EfCoreApiKeyRepository.CountAllActiveAsync`.
  - `src/web/` — Hiển thị đúng huy hiệu `Đã hết hạn` / `Expired` (`amber`) trên trang `/api-keys` khi khóa còn `isActive = true` nhưng đã quá `expiresAt`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Lỗ hổng bỏ qua `ExpiresAt` của API Key:**
   * `PgxDocumentRepository.GetApiKeyBySecretHash` trước đây chỉ `SELECT id, user_id, scopes, is_active`, payload Redis của `.NET` chưa có `expiresAt`, và `AuthMiddleware` chưa kiểm tra hạn dùng $\rightarrow$ API Key đã quá hạn vẫn ký số và xác thực được bình thường.
   * **Giải pháp:** Đồng bộ `expiresAt` (`*time.Time` RFC3339 / ISO-8601) xuyên suốt PostgreSQL $\leftrightarrow$ Redis (`qs_key:{hash}`) $\leftrightarrow$ `domain.ApiKeyCacheItem`; trả `401 API_KEY_EXPIRED` tại `RequireAuth` và từ chối gắn danh tính tại `OptionalAuth`.
2. **`LastUsedAt` luôn `NULL`:**
   * Chưa có nơi nào ghi nhận thời điểm dùng khóa khi gọi Go Crypto Engine.
   * **Giải pháp (`AGENT.md` §5.1):** Dùng **Bounded Buffered Channel** (`buffer 256`, 2 worker goroutines) kết hợp bộ lọc debounce `60s` theo `apiKeyId` trong RAM và câu lệnh SQL đơn điệu `UPDATE api_keys SET last_used_at = GREATEST(COALESCE(last_used_at, $2), $2) WHERE id = $1`. Toàn bộ thao tác gửi channel được bọc mutex cùng cờ `closed` để an toàn tuyệt đối và không bao giờ chặn luồng HTTP.
3. **Đồng bộ toàn diện `.NET`, Redis Degraded Mode & Web UI:**
   * Bảo vệ `r == nil || r.client == nil` trong `redis_adapter.go` và `m.authCachePort != nil` trong `auth_middleware.go` để tránh panic typed-nil khi Redis mất kết nối lúc khởi động.
   * Cập nhật `EfCoreApiKeyRepository.CountAllActiveAsync` loại trừ khóa quá hạn (`x.ExpiresAt == null || x.ExpiresAt > now`) để KPI Admin khớp thực tế, và thêm rule `ExpiresAt > UtcNow` vào `CreateApiKeyRequestValidator`.
   * Cập nhật `api-keys-manager.tsx` hiển thị trạng thái `Đã hết hạn` / `Expired` thay vì báo xanh `Đang bật` cho các khóa đã quá hạn.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `Go` Domain | `[MODIFY]` | `src/crypto-engine/internal/core/domain/verification.go` | Thêm `ExpiresAt *time.Time` (`json:"expiresAt,omitempty"`) và `IsExpired(now time.Time) bool` vào `ApiKeyCacheItem` |
| `Go` Outbound Port | `[MODIFY]` | `src/crypto-engine/internal/core/ports/outbound.go` | Thêm `UpdateApiKeyLastUsedAt(ctx context.Context, apiKeyId string, usedAt time.Time) error` vào `DocumentRepositoryPort` |
| `Go` Postgres Adapter | `[MODIFY]` | `src/crypto-engine/internal/adapters/outbound/postgres/pgx_repository.go` | Đọc thêm `expires_at` trong `GetApiKeyBySecretHash`; triển khai `UpdateApiKeyLastUsedAt` bằng `GREATEST(COALESCE(...))` |
| `Go` Redis Adapter | `[MODIFY]` | `src/crypto-engine/internal/adapters/outbound/redis/redis_adapter.go` | Bổ sung kiểm tra `r == nil` tránh typed-nil panic khi chạy ở chế độ không có Redis |
| `Go` Auth Middleware & Main | `[MODIFY]` | `src/crypto-engine/internal/adapters/inbound/http/auth_middleware.go`, `src/crypto-engine/cmd/server/main.go` | Kiểm tra `IsExpired` (`401 API_KEY_EXPIRED`), warm cache & kiểm tra scope `verify` trong `OptionalAuth`, worker nền ghi `last_used_at` (throttle 60s) + `Close()` khi shutdown |
| `.NET` App Service, Validator & Repo | `[MODIFY]` | `src/management/src/QuickSign.Application/Services/ApiKeyAppService.cs`, `src/management/src/QuickSign.Application/Validators/CreateApiKeyRequestValidator.cs`, `src/management/src/QuickSign.EntityFrameworkCore/Repositories/EfCoreApiKeyRepository.cs` | Ghi `expiresAt` vào Redis cache; validate `ExpiresAt > UtcNow`; lọc `ExpiresAt == null \|\| ExpiresAt > now` khi đếm active API keys |
| `Next.js` UI & Locales | `[MODIFY]` | `src/web/src/features/api-keys/components/api-keys-manager.tsx`, `src/web/src/locales/vi/dashboard.json`, `src/web/src/locales/en/dashboard.json` | Hiển thị badge `statusExpired` (`amber`) cho khóa quá hạn và chặn chọn ngày quá khứ trên form tạo khóa |
| Automated Tests | `[MODIFY]` | `src/crypto-engine/tests/unit/auth_middleware_test.go`, `src/crypto-engine/tests/unit/signing_service_test.go`, `src/crypto-engine/tests/integration/http_signing_verification_integration_test.go`, `src/management/test/QuickSign.Application.Tests/ApiKeys/ApiKeyAppServiceTests.cs` | Cập nhật mock `DocumentRepositoryPort`, bổ sung unit tests cho `API_KEY_EXPIRED`, `OptionalAuth`, throttle `last_used_at`, và JSON `expiresAt` từ `.NET` |

---

## 4. Error Codes Impact
* Không phát sinh mã lỗi mới. Thực thi mã lỗi `API_KEY_EXPIRED` (`401`) đã đăng ký sẵn trong `docs/error_codes.md` và `src/web/src/locales/{vi,en}/errors.json`.

---

## 5. Performance & Background Offloading
* Tuân thủ `AGENT.md` §5.1:
  * Luồng xác thực API Key đọc Redis `O(1)` (`qs_key:{hash}`); chỉ truy vấn PostgreSQL khi cache miss.
  * Thao tác ghi `api_keys.last_used_at` được đẩy sang **Bounded Worker Pool** (`buffer = 256`, non-blocking drop nếu đầy) kèm debounce `60 giây` cho mỗi `apiKeyId` (tự dọn bảng nhớ tạm khi vượt `2048` mục để giới hạn RAM), giảm >99% tải ghi DB dưới lưu lượng cao.

---

## 6. Execution Checklist

- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (`Go` Domain, Port, Postgres & Redis):** Bổ sung `ExpiresAt`/`IsExpired`, cập nhật `GetApiKeyBySecretHash`, thêm `UpdateApiKeyLastUsedAt`, và thêm nil-guard cho `RedisAuthCacheAdapter`.
- [x] **Bước 2 (`Go` Middleware & Main):** Thực thi `401 API_KEY_EXPIRED`, chuẩn hóa `OptionalAuth`, cài đặt bounded async worker + throttle 60s + `Close()` tại `auth_middleware.go` và gọi `authMiddleware.Close()` trong `main.go`.
- [x] **Bước 3 (`.NET` & `Next.js`):** Thêm `expiresAt` vào payload Redis ở `ApiKeyAppService.cs`, thêm rule `ExpiresAt > UtcNow` ở `CreateApiKeyRequestValidator.cs`, cập nhật `EfCoreApiKeyRepository.CountAllActiveAsync`, và hiển thị badge `statusExpired` trên `/api-keys`.
- [x] **Bước 4 (Testing):** Cập nhật test mocks và viết unit tests mới trên cả `Go` và `.NET`; chạy `go vet ./...`, `go test ./...` (**53/53 PASS**), `dotnet build` & `dotnet test` (**74/74 PASS**), `tsc --noEmit` & `vitest` (**45/45 PASS**).
- [x] **Bước 5 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và lưu trữ vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | API Key còn hạn (`ExpiresAt` ở tương lai hoặc `nil`) gọi `RequireAuth("sign")` | Trả `200 OK`, gắn `UserIDContextKey` + `ApiKeyIDContextKey`, và worker nền cập nhật `last_used_at` |
| **Security / Failure** | API Key có `ExpiresAt <= UtcNow` gọi `RequireAuth("sign")` | Chặn ngay với `401 API_KEY_EXPIRED`, không gọi handler, không cập nhật `last_used_at` |
| **Edge / Boundary** | API Key hết hạn hoặc thiếu quyền `verify` gửi vào `OptionalAuth` (`/api/v1/verify/file`) | Bỏ qua khóa (xử lý ẩn danh), không gắn `ApiKeyIDContextKey`, không cập nhật `last_used_at` |
| **Performance / Concurrency** | Gửi 10 request liên tiếp trong 1 giây bằng cùng 1 API Key rồi gọi `mw.Close()` | Chỉ thực thi đúng `1` lần `UpdateApiKeyLastUsedAt` nhờ throttle 60s; không phát sinh data race |
| **Cross-Service Sync** | `.NET` tạo khóa có `ExpiresAt` và khóa `ExpiresAt = null`, ghi JSON vào Redis | Payload chứa `expiresAt` chuẩn ISO-8601/null; Go unmarshal chính xác sang `*time.Time` |
