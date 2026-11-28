# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## ĐỒNG BỘ REDIS CACHE KEY API KEY GIỮA `.NET` VÀ `GO` + CHUẨN HÓA QUYỀN ADMIN THU HỒI

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-2-REDIS-APIKEY-SYNC`
* **File Kế Hoạch:** `docs/plans/active/2026-11-27-fix-2-redis-apikey-cache-sync.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã triển khai & kiểm chứng 68/68 .NET tests + 50/50 Go tests PASS)*
* **Mức Độ Ưu Tiên:** `HIGH` (Bảo mật thu hồi khóa tức thì)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Thống nhất hằng số prefix Redis key `qs_key:{hash}` (đồng bộ tài liệu đặc tả), bổ sung TTL 15 phút đồng nhất, sửa kiểm tra quyền thu hồi dùng `_currentUserService.IsAdmin` thay vì `IsInRole("Admin")`, và bổ sung unit tests.
  - `src/crypto-engine/` — Sửa `RedisAuthCacheAdapter` đổi prefix từ `quicksign:apikey:` sang `qs_key:` để khớp tuyệt đối với `.NET` và bổ sung kiểm thử đơn vị cho key format & JSON payload compatibility.
  - `docs/` — Xác nhận đồng bộ prefix `qs_key:{hash}` trong `docs/quicksign_api_specification.md`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
* **Nguyên nhân:** `.NET` (`ApiKeyAppService.cs`) ghi/xóa cache theo key `qs_key:{hash}`, còn `Go` (`redis_adapter.go`) lại đọc/ghi theo `quicksign:apikey:{hash}` với TTL 15 phút. Khi thu hồi API Key trên Web, Go không bao giờ thấy bản ghi bị xóa và tiếp tục chấp nhận khóa cũ tối đa 15 phút.
* **Quyết định chuẩn hóa:**
  * Dùng chung duy nhất prefix **`qs_key:{hash}`** (đã ghi rõ trong `docs/quicksign_api_specification.md` mục 4.3).
  * Chuẩn hóa JSON schema lưu trong Redis giữa `.NET` và `Go` (`id`, `userId`, `scopes`, `isActive`, `expiresAt` — tương thích sẵn cho Plan 4) với TTL `15 phút`.
  * Sửa `ApiKeyAppService.RevokeApiKeyAsync` dùng `_currentUserService.IsAdmin` để hỗ trợ đủ `Admin`, `admin`, `sso-admin`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Domain.Shared Constant | `[NEW]` | `src/management/src/QuickSign.Domain.Shared/ApiKeys/ApiKeyCacheConsts.cs` | Định nghĩa `KeyPrefix = "qs_key:"` và `DefaultTtl = TimeSpan.FromMinutes(15)` |
| `.NET` Application Service | `[MODIFY]` | `src/management/src/QuickSign.Application/Services/ApiKeyAppService.cs` | Dùng `ApiKeyCacheConsts`, set TTL 15 phút khi tạo, xóa đúng `qs_key:{hash}` khi thu hồi (chống lỗi Redis bằng try/catch log warning), đổi `IsInRole("Admin")` $\rightarrow$ `IsAdmin` |
| `Go` Domain & Redis Adapter | `[MODIFY]` | `src/crypto-engine/internal/core/domain/verification.go`, `src/crypto-engine/internal/adapters/outbound/redis/redis_adapter.go` | Bổ sung JSON tag camelCase (`id`, `userId`, `scopes`, `isActive`) cho `ApiKeyCacheItem`; định nghĩa hằng số `apiKeyCachePrefix = "qs_key:"` dùng thống nhất cho cả `GetApiKey` và `SetApiKey` |
| Unit Tests | `[NEW]` / `[MODIFY]` | `src/management/test/QuickSign.Application.Tests/ApiKeys/ApiKeyAppServiceTests.cs`, `src/crypto-engine/tests/unit/auth_middleware_test.go` | Kiểm thử đồng bộ key `qs_key:{hash}`, JSON deserialization giữa `.NET` $\leftrightarrow$ `Go`, và quyền thu hồi của `admin`/`sso-admin` |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Tái sử dụng `API_KEY_NOT_FOUND` (`404`), `API_KEY_REVOKED` (`401`), `FORBIDDEN_ACCESS` (`403`).

---

## 5. Performance & Background Offloading
* Đảm bảo Go đọc trúng cache do `.NET` warm sẵn ngay khi tạo API Key (`O(1)` lookup trên Redis, giảm 1 query DB cho lần gọi đầu tiên) và vô hiệu hóa tức thì (`< 5ms`) khi thu hồi.

---

## 6. Execution Checklist

- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (`.NET`):** Tạo `ApiKeyCacheConsts.cs`, cập nhật `ApiKeyAppService.cs` (dùng hằng số `qs_key:`, TTL 15m, dùng `IsAdmin`).
- [x] **Bước 2 (`Go`):** Cập nhật `redis_adapter.go` dùng `qs_key:` cho cả `GetApiKey` và `SetApiKey`.
- [x] **Bước 3 (Testing):** Viết unit tests cho `ApiKeyAppServiceTests` và xác minh JSON payload `.NET` parse khớp `domain.ApiKeyCacheItem` trên Go; chạy `dotnet test` và `go test`.
- [x] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Tạo API Key trên `.NET` $\rightarrow$ gọi Go `X-API-Key` | Go đọc trúng cache `qs_key:{hash}` không cần query DB |
| **Security / Failure** | Thu hồi API Key trên `.NET` $\rightarrow$ gọi lại ngay Go `X-API-Key` | Key `qs_key:{hash}` bị xóa ngay; Go query DB thấy `is_active = false` và trả `401 API_KEY_REVOKED` tức thì |
| **Edge / Boundary** | Admin với role `sso-admin` hoặc `admin` thu hồi API Key của user khác | Được phép (`204 No Content`) thay vì bị chặn `403` |
