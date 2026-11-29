# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-11: KÍCH HOẠT FLUENTVALIDATION, BẢO VỆ DOMAIN/PHÂN TRANG, REDIS GRACEFUL BOOT & CHỐNG RETRY LỆCH KHÓA gRPC (.NET + VAULT CAS)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-11-DOTNET-VALIDATION-DOMAIN-RESILIENCE`
* **File Kế Hoạch:** `docs/plans/archived/2026-11-28-fix-11-dotnet-validation-domain-and-resilience.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành, kiểm thử .NET & Go PASS 100% và lưu trữ)*
* **Mức Độ Ưu Tiên:** `HIGH` (Kích hoạt toàn bộ input validation, ngăn thu hồi gian lận mốc tương lai, ngăn crash Redis lúc boot và chống lệch khóa Vault)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — `QuickSign.HttpApi.Host/Filters/FluentValidationActionFilter.cs`, `HostConfigurationExtensions.cs`, `CreateApiKeyRequestValidator.cs`, `DocumentAppService.cs`, `CertificateAppService.cs`, `Certificate.cs`, `QuickSign.Infrastructure/DependencyInjection.cs`, `CryptoEngineGrpcService.cs`, và unit tests.
  - `src/crypto-engine/` — `internal/adapters/outbound/vault/hashicorp_vault.go` (`vaultapi.WithCheckAndSet(0)`).
  - `docs/error_codes.md`, `src/web/src/locales/{vi,en}/errors.json`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Kích hoạt `FluentValidation` & validate `Scopes` API Key:**
   * Tạo `FluentValidationActionFilter : IAsyncActionFilter` tại `QuickSign.HttpApi.Host/Filters/` (tuân thủ biên layer 9-project của `AGENT.md`) và đăng ký vào `MvcOptions.Filters`.
   * Cập nhật `CreateApiKeyRequestValidator.cs` chỉ cho phép `Scopes` trong tập `{ "sign", "verify" }`.
2. **Clamp phân trang `DocumentAppService`:**
   * Áp dụng `Math.Max(0, skipCount)` và `Math.Clamp(maxResultCount, 1, 100)` trong `GetMyDocumentsAsync` và `GetVerificationHistoryAsync`.
3. **Chặn ngày thu hồi trong tương lai:**
   * Chặn `invalidatedFrom > DateTimeOffset.UtcNow.AddSeconds(5)` tại `Certificate.Revoke` và `CertificateAppService.RotateDefaultCertificateAsync`; cập nhật `INVALID_REVOCATION_TIMESTAMP` trong `docs/error_codes.md` và `src/web/src/locales/{vi,en}/errors.json`.
4. **Redis Graceful Boot & Chống Retry Lệch Khóa Vault:**
   * Bật `options.AbortOnConnectFail = false` trong `QuickSign.Infrastructure/DependencyInjection.cs`.
   * Tách `_keygenRetryPolicy` (chỉ retry `Unavailable`, không retry `DeadlineExceeded`) và `_idempotentRetryPolicy` trong `CryptoEngineGrpcService.cs`.
   * Thêm `vaultapi.WithCheckAndSet(0)` vào `StorePrivateKey` tại `hashicorp_vault.go`.

---

## 3. Execution Checklist
- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (FluentValidation):** Tạo `FluentValidationActionFilter`, đăng ký trong `HostConfigurationExtensions.cs`, bổ sung rule `Scopes` cho `CreateApiKeyRequestValidator`.
- [x] **Bước 2 (Domain & Pagination):** Clamp phân trang ở `DocumentAppService`; chặn `invalidatedFrom` tương lai ở `Certificate.Revoke` và `CertificateAppService.RotateDefaultCertificateAsync`.
- [x] **Bước 3 (Redis & gRPC Resilience):** Bật `AbortOnConnectFail = false` trong `QuickSign.Infrastructure/DependencyInjection.cs`; tách retry policy trong `CryptoEngineGrpcService.cs`; thêm `WithCheckAndSet(0)` trong `hashicorp_vault.go`.
- [x] **Bước 4 (Testing & Docs):** Cập nhật `docs/error_codes.md` & locales; viết unit tests; chạy `dotnet build` & `dotnet test` (**93/93 PASS**) và `go vet` / `go build` / `go test` (**PASS**).
- [x] **Bước 5 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.
