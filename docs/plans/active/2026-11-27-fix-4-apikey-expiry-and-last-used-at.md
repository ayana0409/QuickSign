# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## THỰC THI `ApiKey.ExpiresAt` (`API_KEY_EXPIRED`) & CẬP NHẬT BẤT ĐỒNG BỘ `ApiKey.LastUsedAt` TẠI GO CRYPTO ENGINE

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-4-APIKEY-EXPIRY-AND-LAST-USED`
* **File Kế Hoạch:** `docs/plans/active/2026-11-27-fix-4-apikey-expiry-and-last-used-at.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa sửa mã nguồn ứng dụng)*
* **Mức Độ Ưu Tiên:** `HIGH` (Bảo mật vòng đời khóa tích hợp & nhật ký sử dụng)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — Thêm `ExpiresAt *time.Time` vào `domain.ApiKeyCacheItem`, bổ sung phương thức `IsExpired(now time.Time) bool`, query cột `expires_at` trong `PgxDocumentRepository.GetApiKeyBySecretHash`, thêm `UpdateApiKeyLastUsedAt` vào `DocumentRepositoryPort` & `PgxDocumentRepository`, chặn API Key hết hạn bằng `401 API_KEY_EXPIRED` tại `AuthMiddleware` (`RequireAuth` & `OptionalAuth`), và chạy **Bounded Async Worker** cập nhật `api_keys.last_used_at` không chặn HTTP request (`AGENT.md` §5.1).
  - `src/management/` — Bổ sung trường `expiresAt` vào payload Redis khi `ApiKeyAppService.CreateApiKeyAsync` warm cache.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
* **Vấn đề:**
  1. `GetApiKeyBySecretHash` không đọc cột `expires_at`, payload cache Redis không chứa `expiresAt`, và `AuthMiddleware` chưa kiểm tra hết hạn $\rightarrow$ API Key quá hạn vẫn ký/xác thực được bình thường.
  2. Cột `api_keys.last_used_at` luôn là `NULL` nên UI trang `/api-keys` lúc nào cũng hiển thị *"Chưa sử dụng"*.
* **Giải pháp:**
  1. Đồng bộ trường `expiresAt` (`*time.Time` ISO-8601 / RFC3339) trên DB query, Redis JSON, và `domain.ApiKeyCacheItem`.
  2. Trong `AuthMiddleware.RequireAuth`: sau khi kiểm tra `!item.IsActive` (`401 API_KEY_REVOKED`), kiểm tra `item.IsExpired(time.Now().UTC())` $\rightarrow$ trả `401 API_KEY_EXPIRED`. Trong `OptionalAuth`: bỏ qua key nếu đã hết hạn.
  3. **Background Offloading (`AGENT.md` §5.1):** Tạo một bounded buffered channel (`chan string`, buffer `256`) + worker nền + throttle đơn giản trong RAM (ví dụ chỉ ghi DB tối đa 1 lần mỗi 60 giây cho cùng 1 `apiKeyId`) để cập nhật `UPDATE api_keys SET last_used_at = NOW() WHERE id = $1` mà không gây áp lực ghi PostgreSQL hay tăng độ trễ API ký/xác thực; thoát an toàn qua `Close()` khi shutdown.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `Go` Domain | `[MODIFY]` | `src/crypto-engine/internal/core/domain/verification.go` (hoặc file chứa `ApiKeyCacheItem`) | Thêm `ExpiresAt *time.Time` (`json:"expiresAt,omitempty"`) và helper `IsExpired(now time.Time) bool` |
| `Go` Outbound Port & Postgres | `[MODIFY]` | `src/crypto-engine/internal/core/ports/outbound.go`, `src/crypto-engine/internal/adapters/outbound/postgres/pgx_repository.go` | Bổ sung `expires_at` vào `SELECT` của `GetApiKeyBySecretHash`; thêm `UpdateApiKeyLastUsedAt(ctx context.Context, apiKeyId string, usedAt time.Time) error` |
| `Go` Middleware & Main | `[MODIFY]` | `src/crypto-engine/internal/adapters/inbound/http/auth_middleware.go`, `src/crypto-engine/cmd/server/main.go` | Kiểm tra `item.IsExpired(...)` trả `401 API_KEY_EXPIRED` (và bỏ qua ở `OptionalAuth`); đẩy `item.ID` vào bounded async worker (kèm throttle 60s) để cập nhật `last_used_at`; gọi `authMiddleware.Close()` khi graceful shutdown |
| `.NET` Cache Payload | `[MODIFY]` | `src/management/src/QuickSign.Application/Services/ApiKeyAppService.cs` | Bổ sung `expiresAt = apiKey.ExpiresAt` vào JSON cache Redis |
| Unit Tests | `[MODIFY]` | `src/crypto-engine/tests/unit/auth_middleware_test.go`, `src/crypto-engine/tests/unit/signing_service_test.go` | Thêm mock `UpdateApiKeyLastUsedAt`, test API Key hết hạn trả `401 API_KEY_EXPIRED`, API Key còn hạn gọi cập nhật `last_used_at` bất đồng bộ |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Thực thi đúng mã lỗi `API_KEY_EXPIRED` (`401`) đã đăng ký sẵn tại `docs/error_codes.md` và `src/web/src/locales/{vi,en}/errors.json`.

---

## 5. Performance & Background Offloading
* Tuân thủ chặt `AGENT.md` §5.1: `UpdateApiKeyLastUsedAt` chạy hoàn toàn bất đồng bộ qua bounded channel (`buffer 256`, drop-on-full non-blocking) kèm debounce 60 giây theo `apiKeyId` để tránh bão `UPDATE` khi hệ thống đối tác gọi hàng trăm request/giây bằng cùng 1 API Key.

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (`Go` Domain, Port & Postgres):** Thêm `ExpiresAt` + `IsExpired` vào `ApiKeyCacheItem`; cập nhật `GetApiKeyBySecretHash` và thêm `UpdateApiKeyLastUsedAt`.
- [ ] **Bước 2 (`Go` Middleware & `.NET` Cache):** Thực thi check `API_KEY_EXPIRED` và bounded async worker ghi `last_used_at` tại `auth_middleware.go` + `main.go`; bổ sung `expiresAt` vào `ApiKeyAppService.cs`.
- [ ] **Bước 3 (Testing):** Viết unit tests cho key hết hạn, key không đặt hạn (`ExpiresAt == nil`), và xác minh cập nhật `last_used_at`; chạy `go vet ./...`, `go test -v -race ./...`, và `dotnet test`.
- [ ] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | API Key còn hạn (`ExpiresAt` ở tương lai hoặc `nil`) gọi `RequireAuth("sign")` | Cho phép đi tiếp (`200 OK`) và kích hoạt cập nhật `last_used_at` bất đồng bộ |
| **Security / Failure** | API Key có `ExpiresAt` ở quá khứ gọi `RequireAuth` | Trả `401 API_KEY_EXPIRED`, không cập nhật `last_used_at` |
| **Edge / Boundary** | API Key đã hết hạn gửi kèm vào `OptionalAuth` | Bỏ qua key, không gắn `UserIDContextKey` / `ApiKeyIDContextKey` |
| **Edge / Boundary** | Gọi 10 request liên tiếp trong 1 giây bằng cùng 1 API Key | Chỉ thực thi 1 lần `UPDATE last_used_at` nhờ throttle 60s, không block HTTP |
