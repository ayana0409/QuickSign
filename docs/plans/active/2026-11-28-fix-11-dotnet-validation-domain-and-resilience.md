# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-11: KÍCH HOẠT FLUENTVALIDATION, BẢO VỆ DOMAIN/PHÂN TRANG, REDIS GRACEFUL BOOT & CHỐNG RETRY LỆCH KHÓA gRPC (.NET + VAULT CAS)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-11-DOTNET-VALIDATION-DOMAIN-RESILIENCE`
* **File Kế Hoạch:** `docs/plans/active/2026-11-28-fix-11-dotnet-validation-domain-and-resilience.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa chỉnh sửa mã nguồn)*
* **Mức Độ Ưu Tiên:** `HIGH` (Kích hoạt toàn bộ input validation, ngăn thu hồi gian lận mốc tương lai, ngăn crash Redis lúc boot và chống lệch khóa Vault)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — `QuickSign.HttpApi` (thêm `FluentValidationActionFilter`), `QuickSign.Application/Validators/CreateApiKeyRequestValidator.cs`, `QuickSign.Application/Services/DocumentAppService.cs`, `CertificateAppService.cs`, `QuickSign.Domain/Certificates/Certificate.cs`, `QuickSign.Infrastructure/DependencyInjection.cs`, `QuickSign.Infrastructure/Cryptography/CryptoEngineGrpcService.cs`, và unit tests.
  - `src/crypto-engine/` — `internal/adapters/outbound/vault/hashicorp_vault.go` (bổ sung `KVv2` Check-And-Set `cas=0` khi tạo mới khóa để đảm bảo tính bất biến/không ghi đè).
  - `docs/` — Cập nhật mô tả `INVALID_REVOCATION_TIMESTAMP` trong `docs/error_codes.md`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Toàn bộ FluentValidation Validators đang là dead code & `CreateApiKeyRequestValidator` chưa đủ rule:**
   * Validators đã đăng ký qua `AddValidatorsFromAssemblyContaining` nhưng chưa có ActionFilter chạy tự động; `CreateApiKeyRequestValidator` chưa kiểm tra tập `Scopes` (`sign`, `verify`) và `ExpiresAt > DateTimeOffset.UtcNow`.
   * **Giải pháp:**
     - Tạo `FluentValidationActionFilter : IAsyncActionFilter` trong `QuickSign.HttpApi/Filters/` và đăng ký trong `AddHttpApiControllers()` (`QuickSign.HttpApi/DependencyInjection.cs`). Filter sẽ tự resolve `IValidator<T>` cho mỗi argument trong `ActionExecutingContext.ActionArguments`, gọi `ValidateAsync`, và khi lỗi trả về `400 INVALID_PAYLOAD` kèm `details` đúng cấu trúc ADR 0001 (khớp `InvalidModelStateResponseFactory`).
     - Cập nhật `CreateApiKeyRequestValidator.cs`: kiểm tra mọi token trong `Scopes` (tách bằng `,`) phải nằm trong tập cho phép `{ "sign", "verify" }`, không rỗng, không chứa scope rác; kiểm tra `ExpiresAt` (nếu có giá trị) phải lớn hơn `DateTimeOffset.UtcNow`.
2. **Thiếu giới hạn phân trang (`DocumentAppService`):**
   * `GetMyDocumentsAsync` và `GetVerificationHistoryAsync` không giới hạn `skipCount`/`maxResultCount`, dễ bị DoS bộ nhớ hoặc lỗi `500` từ PostgreSQL nếu truyền số âm.
   * **Giải pháp:** Áp dụng `Math.Max(0, skipCount)` và `Math.Clamp(maxResultCount, 1, 100)` giống `AdminAppService.GetCertificatesAsync`.
3. **Thiếu chặn ngày thu hồi trong tương lai (`Certificate.Revoke` & `RotateDefaultCertificateAsync`):**
   * Chỉ chặn `invalidatedFrom < CreatedAt`, cho phép đặt năm `2099` làm vô hiệu hóa hoàn toàn việc thu hồi khi Go verify.
   * **Giải pháp:** Chặn thêm `invalidatedFrom > DateTimeOffset.UtcNow.AddSeconds(5)` (cho phép sai lệch đồng hồ tối đa 5 giây) tại cả `Certificate.Revoke` và `CertificateAppService.RotateDefaultCertificateAsync`, ném `BusinessException(QuickSignDomainErrorCodes.InvalidRevocationTimestamp, ..., 400)`.
4. **Lỗi khởi động Redis cứng (`Infrastructure/DependencyInjection.cs`):**
   * `ConnectionMultiplexer.Connect(redisConfig)` mặc định `AbortOnConnectFail = true`, làm crash khi Redis chưa sẵn sàng lúc boot.
   * **Giải pháp:** Parse bằng `ConfigurationOptions.Parse(redisConfig)`, đặt `options.AbortOnConnectFail = false` trước khi gọi `ConnectionMultiplexer.Connect(options)` để `RedisCacheService` vận hành suy giảm đúng thiết kế.
5. **Retry gRPC trên thao tác không idempotent (`CryptoEngineGrpcService.cs`):**
   * `GenerateCertificateKeyPairAsync` dùng chung `_retryPolicy` có `DeadlineExceeded`, dễ gây ghi đè version mới trên Vault hoặc race condition lệch cặp khóa giữa Vault và PostgreSQL.
   * **Giải pháp:**
     - Trong `CryptoEngineGrpcService`, tách 2 policy: `_idempotentRetryPolicy` (retry 3 lần cho cả `Unavailable` & `DeadlineExceeded`, dùng cho `DeleteCertificateKeyPairAsync` và `DeleteSignedDocumentsAsync`) và `_keygenRetryPolicy` cho `GenerateCertificateKeyPairAsync` (**không retry `DeadlineExceeded`**, chỉ retry `Unavailable` tối đa **2 lần**).
     - Phía Go (`hashicorp_vault.go`), thêm tùy chọn `vaultapi.WithCheckAndSet(0)` (KV v2 CAS = 0: chỉ cho phép ghi khi path chưa tồn tại) trong `StorePrivateKey` để bảo đảm không bao giờ ghi đè version lên một `certificateId` đã tạo.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| HttpApi Validation Filter | `[NEW]` / `[MODIFY]` | `src/management/src/QuickSign.HttpApi/Filters/FluentValidationActionFilter.cs`, `QuickSign.HttpApi/DependencyInjection.cs`, `QuickSign.HttpApi/QuickSign.HttpApi.csproj` | Thêm filter tự động chạy `IValidator<T>` từ DI và trả `400 INVALID_PAYLOAD` chuẩn ADR 0001 |
| Validators | `[MODIFY]` | `src/management/src/QuickSign.Application/Validators/CreateApiKeyRequestValidator.cs` | Bổ sung validate `Scopes` thuộc tập `{sign, verify}` và `ExpiresAt > UtcNow` |
| Domain & Services | `[MODIFY]` | `QuickSign.Domain/Certificates/Certificate.cs`, `QuickSign.Application/Services/CertificateAppService.cs`, `DocumentAppService.cs` | Chặn `invalidatedFrom` tương lai; clamp `skipCount`/`maxResultCount` (`0..`, `1..100`) |
| Infrastructure | `[MODIFY]` | `QuickSign.Infrastructure/DependencyInjection.cs`, `Cryptography/CryptoEngineGrpcService.cs` | Bật `AbortOnConnectFail = false` cho Redis; tách retry policy không retry `DeadlineExceeded` cho `GenerateCertificateKeyPairAsync` |
| Go Vault Adapter | `[MODIFY]` | `src/crypto-engine/internal/adapters/outbound/vault/hashicorp_vault.go` | Dùng `KVv2.Put` với `vaultapi.WithCheckAndSet(0)` chống ghi đè version khóa |
| Docs & Unit Tests | `[MODIFY]` / `[NEW]` | `docs/error_codes.md`, `QuickSign.Application.Tests/...`, `QuickSign.Domain.Tests/Certificates/CertificateTests.cs`, `QuickSign.Infrastructure.Tests/CryptoEngineGrpcServiceTests.cs` | Cập nhật mô tả `INVALID_REVOCATION_TIMESTAMP`; viết đầy đủ unit tests cho validator, action filter, pagination clamp, future revocation, và non-retry `DeadlineExceeded` |

---

## 4. Error Codes Impact
* Cập nhật mô tả kỹ thuật và thông điệp UI (`vi`/`en`) cho mã `INVALID_REVOCATION_TIMESTAMP` trong `docs/error_codes.md` (và `src/web/src/locales/{vi,en}/errors.json` nếu cần làm rõ cả mốc sớm hơn ngày tạo lẫn mốc trong tương lai).
* Tái sử dụng `INVALID_PAYLOAD` (400) cho toàn bộ lỗi FluentValidation.

---

## 5. Performance & Background Offloading
* Clamp `maxResultCount` tối đa `100` giúp ngăn các truy vấn kéo hàng chục nghìn bản ghi gây nghẽn RAM và PostgreSQL.
* `AbortOnConnectFail = false` cho phép `StackExchange.Redis` tự động kết nối lại nền (background reconnect) mà không chặn quá trình khởi động tiến trình `.NET`.

---

## 6. Execution Checklist
- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (FluentValidation):** Tạo `FluentValidationActionFilter`, đăng ký trong `QuickSign.HttpApi`, bổ sung rule `Scopes` & `ExpiresAt` cho `CreateApiKeyRequestValidator`.
- [ ] **Bước 2 (Domain & Pagination):** Clamp phân trang ở `DocumentAppService`; chặn `invalidatedFrom` tương lai ở `Certificate.Revoke` và `CertificateAppService.RotateDefaultCertificateAsync`.
- [ ] **Bước 3 (Redis & gRPC Resilience):** Bật `AbortOnConnectFail = false` trong `QuickSign.Infrastructure/DependencyInjection.cs`; tách retry policy trong `CryptoEngineGrpcService.cs`; thêm `WithCheckAndSet(0)` trong `hashicorp_vault.go`.
- [ ] **Bước 4 (Testing & Docs):** Cập nhật `docs/error_codes.md`; viết unit tests; chạy `dotnet build --configuration Release`, `dotnet test`, `go vet ./...`, `go test -v -race ./...`.
- [ ] **Bước 5 (Handover):** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Tạo API Key với `scopes: "sign,verify"` và `expiresAt` tương lai; gọi `GetMyDocumentsAsync(0, 20)` | Hợp lệ, trả `200 OK` |
| **Edge / Boundary** | Gọi `IssueCertificate` với `validityDays: 0` hoặc `4000`, hoặc `CreateApiKey` với `scopes: "admin,sign"` hoặc `expiresAt` quá khứ | `FluentValidationActionFilter` chặn trước khi vào service, trả `400 INVALID_PAYLOAD` kèm `details` |
| **Edge / Boundary** | Gọi `GetMyDocumentsAsync(-10, 5000)` và `GetVerificationHistoryAsync(id, -1, 0)` | Tự động clamp thành `skip=0, max=100` và `skip=0, max=1`, không ném lỗi DB |
| **Security / Failure** | Gọi `Certificate.Revoke(DateTimeOffset.UtcNow.AddDays(1), "test")` | Ném `BusinessException(INVALID_REVOCATION_TIMESTAMP, 400)` |
| **Security / Failure** | `GenerateCertificateKeyPairAsync` nhận `RpcException(StatusCode.DeadlineExceeded)` | Không retry lần 2; trả `503 SERVICE_UNAVAILABLE` ngay; các thao tác idempotent (`DeleteCertificateKeyPairAsync`, `DeleteSignedDocumentsAsync`) vẫn retry bình thường |
