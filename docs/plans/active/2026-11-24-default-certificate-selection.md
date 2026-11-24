# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## CHỨNG THƯ MẶC ĐỊNH KHÔNG HẾT HẠN (AUTO-PROVISIONING, ROTATE) & AUDIT `api_key_id`

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-24-DEFAULT-CERTIFICATE-SELECTION`
* **File Kế Hoạch:** `docs/plans/active/2026-11-24-default-certificate-selection.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa viết code ứng dụng)*
* **Thứ Tự Ưu Tiên:** Nên triển khai **trước** `2026-11-24-signing-appearance-and-paper-size.md`.
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Bổ sung `IsDefault` & `NeverExpires` trên Domain Entity `Certificate`, quy ước mốc RFC 5280 `9999-12-31T23:59:59Z` cho chứng thư không hết hạn, Partial Unique Index trên PostgreSQL, EF Core Migration `AddCertificateIsDefaultAndNeverExpires`, cơ chế **Auto-Provisioning** idempotent khi tạo tài khoản/đăng nhập/truy cập lần đầu, chặn thu hồi trực tiếp chứng thư mặc định của user, API `PUT /api/v1/certificates/{id}/set-default` (chỉ nhận chứng thư `NeverExpires = true`), API `POST /api/v1/certificates/{id}/rotate` (xoay vòng nguyên tử trong 1 transaction), và unit tests.
  - `src/crypto-engine/` — Cập nhật `CertificateEntity` (`IsDefault`, `NeverExpires`), cập nhật truy vấn `GetActiveCertificate` ưu tiên `is_default DESC, created_at DESC` và hỗ trợ `never_expires = TRUE`, cập nhật `SigningService` & `VerificationService` tôn trọng `NeverExpires`, đồng thời bổ sung `ApiKeyID *string` vào `SignPdfInput`/`SignJsonInput` để ghi nhận `signed_documents.api_key_id`.
  - `src/web/` — Cập nhật types & `certificate.service.ts` (`setDefaultCertificate`, `rotateDefaultCertificate`), nâng cấp `certificates-manager.tsx` (nhãn **Không hết hạn**, badge **Mặc định**, nút **Xoay vòng (Rotate)** thay cho Revoke trên chứng thư mặc định, Modal Rotate với chọn thời điểm `invalidatedFrom`, checkbox **Không hết hạn** trong Modal cấp mới), `signing-studio.tsx`, `api-keys-manager.tsx`, và i18n `vi`/`en`.
  - `docs/` — Cập nhật `docs/quicksign_api_specification.md` và `docs/error_codes.md`.

---

## 2. Mục Tiêu & Quyết Định Thiết Kế

1. **Giữ sạch `api_keys`:** API Key chỉ phục vụ xác thực và kiểm soát `Scopes` (`sign`, `verify`). Khi xoay vòng chứng thư mặc định (Rotate), toàn bộ hệ thống tích hợp dùng API Key (không truyền cứng `certificateId`) tiếp tục ký mượt mà bằng chứng thư mặc định mới mà không cần sửa cấu hình.
2. **Chứng thư không hết hạn (`NeverExpires`) tuân chuẩn RFC 5280 §4.1.2.5:**
   * Chuẩn X.509 bắt buộc có trường `NotAfter`. Theo RFC 5280 §4.1.2.5, giá trị chuẩn cho chứng thư không có ngày hết hạn xác định là **`9999-12-31T23:59:59Z`** (`Unix = 253402300799`, tương thích hoàn toàn với Go `crypto/x509`, Protobuf `int64`, PostgreSQL `timestamptz`, và `.NET DateTimeOffset`).
   * Kết hợp lưu song song cột tường minh **`never_expires BOOLEAN NOT NULL DEFAULT FALSE`** cùng `expires_at = 9999-12-31T23:59:59Z` để: (a) không phá vỡ các query/logic hiện tại đang dựa trên `expires_at` non-null; (b) tầng Domain/API/UI có cờ tường minh thay vì kiểm tra magic year `9999`.
3. **Bất biến (Invariants) của Chứng thư Mặc định:**
   * **Mỗi người dùng có tối đa 1 chứng thư mặc định đang `ACTIVE`:** Cưỡng chế bằng PostgreSQL Partial Unique Index `uq_certificates_user_default` trên `(user_id)` với điều kiện `WHERE is_default = true AND status = 'ACTIVE'`.
   * **Chỉ chứng thư không hết hạn (`NeverExpires == true`) và đang `ACTIVE` mới được phép đặt làm mặc định:** Cả luồng cấp mới (`IssueCertificateAsync`) lẫn đặt mặc định (`SetDefaultCertificateAsync`) đều chặn nếu `NeverExpires == false` (`400 CERT_DEFAULT_MUST_NOT_EXPIRE`).
   * **Không cho phép xóa cứng (Hard Delete) mọi chứng thư** (hệ thống không có endpoint Delete) nhằm bảo toàn khóa công khai (`public_key_pem`) phục vụ xác minh tài liệu đã ký trong quá khứ.
   * **Không cho phép User thu hồi trực tiếp (`Revoke`) chứng thư đang là mặc định (`IsDefault == true`):** Trả `400 CERT_DEFAULT_CANNOT_REVOKE` và hướng dẫn người dùng sử dụng **Xoay vòng chứng thư mặc định (`Rotate`)** hoặc chuyển chứng thư không hết hạn khác làm mặc định trước.
   * **Quyền thu hồi khẩn cấp của Admin (`AdminAppService.RevokeAnyCertificateAsync`):** Vẫn cho phép Admin thu hồi khẩn cấp khi tài khoản bị xâm nhập; nếu Admin thu hồi chứng thư mặc định của user, hệ thống tự động promote chứng thư `ACTIVE` + `NeverExpires = true` mới nhất còn lại (nếu có), ngược lại để trống để vô hiệu hóa ngay kẻ tấn công (lần đăng nhập hợp pháp kế tiếp của user sẽ tự cấp mới).
4. **Tự động cấp chứng thư mặc định không hết hạn (Hybrid Eager + Lazy Idempotent Auto-Provisioning):**
   * Vì QuickSign xác thực qua External SSO (không có bảng `users` nội bộ, và có thể có user cũ hoặc user đăng ký trực tiếp trên cổng SSO), giải pháp là xây dựng phương thức idempotent `EnsureDefaultCertificateAsync(userId, userName, email)`:
     * Nếu user đã có chứng thư `is_default = true` đang `ACTIVE` $\rightarrow$ trả về ngay.
     * Nếu chưa có $\rightarrow$ tự tạo 1 chứng thư mặc định không hết hạn (`Algorithm = RSA-2048`, `NeverExpires = true`, `IsDefault = true`, `SubjectName` lấy từ `userName`/`email` hoặc `QuickSign User`).
     * Chống race condition khi 2 request đến đồng thời: dựa trên Partial Unique Index `uq_certificates_user_default` — nếu gặp lỗi trùng `23505`, chạy compensating delete key dư trên Vault rồi đọc lại chứng thư mặc định vừa được tạo.
     * **Miễn kiểm tra giới hạn 5 chứng thư (`MaxActiveCertificatesPerUser`)** chỉ riêng cho thao tác auto-provision khi user chưa có default (tránh lỗi cho tài khoản cũ đang có sẵn 5 chứng thư có hạn).
   * **Điểm kích hoạt (Trigger Points):**
     1. `AuthAppService.RegisterAsync` (best-effort nếu response từ SSO trả về `id`/`userId`).
     2. `AuthAppService.LoginAsync` (best-effort sau khi đăng nhập thành công, giải mã `sub`, `preferred_username`/`name`, `email` từ JWT vừa nhận — lỗi Vault/gRPC chỉ log warning, không làm hỏng đăng nhập).
     3. `CertificateAppService.GetMyCertificatesAsync` & `ApiKeyAppService.CreateApiKeyAsync` (lazy fallback đảm bảo 100% tài khoản cũ/mới luôn có sẵn chứng thư mặc định trước khi quản lý chứng thư, ký số hoặc tích hợp API Key).
5. **Luồng Xoay vòng Chứng thư Mặc định (`POST /api/v1/certificates/{id}/rotate`) khi nghi ngờ lộ khóa:**
   * Sinh cặp khóa mới + X.509 `NeverExpires = true` qua gRPC Go Crypto Engine (lưu private key mới vào Vault).
   * Trong **1 PostgreSQL Transaction duy nhất** (`IUnitOfWork.ExecuteInTransactionAsync`):
     1. Đánh dấu chứng thư mặc định cũ là `REVOKED` (kèm `InvalidatedFrom` mặc định `UtcNow` hoặc mốc lùi thời gian do user chỉ định khi nghi ngờ lộ khóa, và `Reason`), đồng thời gỡ `IsDefault = false` $\rightarrow$ flush `SaveChangesAsync()` để giải phóng slot Unique Index.
     2. Chèn chứng thư mới với `IsDefault = true, NeverExpires = true` $\rightarrow$ flush `SaveChangesAsync()` và commit transaction.
   * **Không bị chặn bởi quota 5/5** vì tổng số chứng thư `ACTIVE` sau khi xoay vòng không đổi (`+1 - 1 = 0`).
   * **An toàn sự cố (Compensating Rollback):** Nếu DB transaction thất bại $\rightarrow$ xóa private key mới trên Vault để tránh key mồ côi, chứng thư cũ giữ nguyên trạng thái.
   * **Defense-in-Depth hậu thu hồi:** Sau khi commit DB thành công, thực hiện best-effort xóa private key của chứng thư cũ khỏi Vault (`DeleteCertificateKeyPairAsync`) vì private key đã thu hồi không bao giờ được dùng ký nữa, trong khi **bản ghi chứng thư + `public_key_pem` vẫn giữ nguyên trong PostgreSQL** để xác minh các tài liệu đã ký trong quá khứ (tài liệu ký trước `invalidated_from` vẫn `VALID`, tài liệu ký sau `invalidated_from` sẽ báo `CERT_REVOKED`).
6. **Thứ tự ưu tiên chọn chứng thư khi ký (`Go Crypto Engine`) & Audit `api_key_id`:**
   * Truyền tường minh `certificateId` $\rightarrow$ dùng đúng chứng thư đó (kiểm tra ownership, `ACTIVE`, và `never_expires = TRUE OR expires_at > NOW()`).
   * Bỏ trống `certificateId` $\rightarrow$ lọc `status = 'ACTIVE' AND (never_expires = TRUE OR expires_at > NOW())` và ưu tiên `ORDER BY is_default DESC, created_at DESC LIMIT 1` (tự động tương thích ngược nếu user cũ chưa đăng nhập lại).
   * Ghi nhận `ApiKeyID *string` từ `ApiKeyIDContextKey` vào `signed_documents.api_key_id` cho cả `SignPdf` và `SignJson`.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

### 3.1. Backend `.NET Management Service` (`src/management`)

| Layer (Project) | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `QuickSign.Domain.Shared` | `[MODIFY]` | `QuickSignDomainErrorCodes.cs`, `Certificates/CertificateConsts.cs` | Bổ sung hằng số `NeverExpiresUtc = 9999-12-31T23:59:59Z`; bổ sung mã lỗi `CERT_DEFAULT_MUST_NOT_EXPIRE`, `CERT_DEFAULT_CANNOT_REVOKE`, `CERT_NOT_DEFAULT` |
| `QuickSign.Domain` | `[MODIFY]` | `Certificates/Certificate.cs` | Thêm `bool IsDefault`, `bool NeverExpires`; constructor nhận `bool neverExpires = false, bool isDefault = false` (enforce: nếu `isDefault` thì phải `neverExpires`); thêm `MarkAsDefault()` (chặn nếu `Status != Active` hoặc `!NeverExpires`), `UnmarkAsDefault()`; cập nhật `Revoke(...)` tự unset `IsDefault = false`; cập nhật `CheckAndMarkExpired()` bỏ qua nếu `NeverExpires == true` |
| `QuickSign.Domain` | `[MODIFY]` | `Certificates/ICertificateManager.cs`, `Certificates/CertificateManager.cs` | Thêm tham số `bool neverExpires = false, bool isDefault = false, bool bypassActiveLimit = false` (dùng `bypassActiveLimit = true` cho luồng Rotate net `0` và Auto-Provisioning lần đầu) |
| `QuickSign.Domain` | `[MODIFY]` | `Repositories/ICertificateRepository.cs`, `Repositories/IUnitOfWork.cs` | Thêm `FindDefaultActiveByUserIdAsync(string userId, CancellationToken)`, `FindLatestActiveNeverExpiringByUserIdAsync(string userId, Guid? excludeCertificateId, CancellationToken)`; thêm `IUnitOfWork.ExecuteInTransactionAsync(Func<CancellationToken, Task>, CancellationToken)` |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Configurations/CertificateConfiguration.cs`, `Repositories/EfCoreCertificateRepository.cs`, `Repositories/EfCoreUnitOfWork.cs` | Map cột `is_default` (`DEFAULT FALSE`, `NOT NULL`) và `never_expires` (`DEFAULT FALSE`, `NOT NULL`); thêm Partial Unique Index `uq_certificates_user_default` (`WHERE is_default = true AND status = 'ACTIVE'`); triển khai repository methods & `ExecuteInTransactionAsync` |
| `QuickSign.EntityFrameworkCore` | `[NEW]` | `Migrations/<Timestamp>_AddCertificateIsDefaultAndNeverExpires.cs` | Migration thêm cột `is_default`, `never_expires`, và Partial Unique Index `uq_certificates_user_default` (không ép chứng thư cũ có hạn thành `never_expires = true`; để Auto-Provisioning xử lý tự nhiên) |
| `QuickSign.Application.Contracts` | `[MODIFY]` | `DTOs/Certificates/IssueCertificateRequestDto.cs`, `CertificateResponseDto.cs`, `Services/ICertificateAppService.cs` | Thêm `bool NeverExpires` & `bool IsDefault` vào `IssueCertificateRequestDto`; thêm `bool IsDefault` & `bool NeverExpires` vào `CertificateResponseDto`; thêm `SetDefaultCertificateAsync`, `RotateDefaultCertificateAsync`, `EnsureDefaultCertificateAsync` |
| `QuickSign.Application.Contracts` | `[NEW]` | `DTOs/Certificates/RotateCertificateRequestDto.cs`, `DTOs/Certificates/RotateCertificateResponseDto.cs` | DTO cho request/response của luồng xoay vòng chứng thư mặc định (`InvalidatedFrom?`, `Reason?`, `Algorithm?`, `SubjectName?` $\rightarrow$ `RevokedCertificateId`, `NewDefaultCertificate`) |
| `QuickSign.Application` | `[MODIFY]` | `Services/CertificateAppService.cs`, `Services/AuthAppService.cs`, `Services/ApiKeyAppService.cs`, `Services/AdminAppService.cs`, `Mappings/QuickSignApplicationAutoMapperProfile.cs` | Triển khai `EnsureDefaultCertificateAsync` (idempotent + xử lý race `23505`), `SetDefaultCertificateAsync`, `RotateDefaultCertificateAsync` (1 transaction + compensating Vault delete + best-effort purge key cũ); chặn user revoke trực tiếp cert default trong `RevokeCertificateAsync` (giữ cờ `allowDefaultRevoke` cho `AdminAppService.RevokeAnyCertificateAsync`); gọi best-effort `EnsureDefaultCertificateAsync` từ `AuthAppService` (login/register), `GetMyCertificatesAsync`, và `CreateApiKeyAsync` |
| `QuickSign.HttpApi` | `[MODIFY]` | `Controllers/CertificatesController.cs` | Bổ sung `PUT /api/v1/certificates/{id:guid}/set-default` và `POST /api/v1/certificates/{id:guid}/rotate` |
| Tests (`.NET`) | `[MODIFY]` | `QuickSign.Domain.Tests/Certificates/CertificateTests.cs`, `QuickSign.Application.Tests/Certificates/CertificateAppServiceTests.cs` | Bổ sung unit tests cho `NeverExpires`, `MarkAsDefault` (chặn cert có hạn), chặn revoke trực tiếp cert default, `RotateDefaultCertificateAsync` (kể cả khi đang 5/5 quota và rollback Vault khi DB lỗi), `EnsureDefaultCertificateAsync` (idempotent), và Admin emergency revoke |

### 3.2. Backend `Go Crypto Engine` (`src/crypto-engine`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Domain | `[MODIFY]` | `internal/core/domain/signing.go`, `internal/core/domain/verification.go` | Thêm `ApiKeyID *string` vào `SignPdfInput` & `SignJsonInput`; thêm `IsDefault bool` và `NeverExpires bool` vào `CertificateEntity` |
| Postgres Adapter | `[MODIFY]` | `internal/adapters/outbound/postgres/pgx_repository.go` | Đọc thêm `is_default`, `never_expires` trong `GetActiveCertificate` & `GetCertificateById`; nhánh `certId == nil` lọc `(never_expires = TRUE OR expires_at > NOW())` và sắp xếp `ORDER BY is_default DESC, created_at DESC LIMIT 1` |
| HTTP Handler & Services | `[MODIFY]` | `internal/adapters/inbound/http/sign_handler.go`, `internal/core/services/signing_service.go`, `internal/core/services/verification_service.go` | Đọc `ApiKeyIDContextKey` truyền xuống `SigningService` lưu vào `signed_documents.api_key_id`; cập nhật kiểm tra hạn `!cert.NeverExpires && ...` ở `SigningService` & `VerificationService` |
| Tests (`Go`) | `[MODIFY]` | `tests/unit/signing_service_test.go`, `tests/unit/verification_service_test.go`, `tests/integration/http_signing_verification_integration_test.go` | Test `ApiKeyID`, test ưu tiên `is_default`, test cert `NeverExpires = true` (RFC 5280 `9999-12-31T23:59:59Z`), test verify tài liệu cũ ký trước/sau `InvalidatedFrom` của chứng thư đã Rotate |

### 3.3. Frontend `Next.js Web Portal` (`src/web`)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Types & Service | `[MODIFY]` | `src/features/certificates/types/certificate.types.ts`, `src/services/certificate.service.ts` | Thêm `isDefault`, `neverExpires` vào DTOs; thêm `RotateCertificateRequestDto`, `RotateCertificateResponseDto`, `setDefaultCertificate(id)`, `rotateDefaultCertificate(id, input)` |
| UI Components | `[MODIFY]` | `src/features/certificates/components/certificates-manager.tsx`, `src/features/signing/components/signing-studio.tsx`, `src/features/api-keys/components/api-keys-manager.tsx` | Hiển thị **Không hết hạn**, badge **Mặc định**, nút **Xoay vòng (Rotate)** + Modal Rotate (kèm chọn `invalidatedFrom`, lý do, thuật toán) cho chứng thư mặc định thay vì nút Revoke; nút **Đặt làm mặc định** chỉ hiện trên chứng thư `ACTIVE` + `neverExpires`; checkbox **Không hết hạn** & **Đặt làm mặc định** trong Modal cấp mới; dropdown chọn mặc định ở `/sign`; ghi chú ở `/api-keys` |
| i18n (`vi` & `en`) | `[MODIFY]` | `src/locales/{vi,en}/dashboard.json`, `src/locales/{vi,en}/errors.json` | Bổ sung text tự nhiên cho trạng thái không hết hạn, mặc định, modal xoay vòng và 3 mã lỗi mới |

### 3.4. Tài Liệu (`docs/`)
* `[MODIFY]` `docs/quicksign_api_specification.md`: Đặc tả `PUT /api/v1/certificates/{id}/set-default`, `POST /api/v1/certificates/{id}/rotate`, và các trường `isDefault`, `neverExpires`.
* `[MODIFY]` `docs/error_codes.md`: Đăng ký `CERT_DEFAULT_MUST_NOT_EXPIRE`, `CERT_DEFAULT_CANNOT_REVOKE`, `CERT_NOT_DEFAULT`.

---

## 4. Error Codes Impact
* Tái sử dụng mã lỗi đã có trong `docs/error_codes.md`:
  * `CERT_INACTIVE` (`400`, `.NET`): Chứng thư không ở trạng thái hoạt động.
  * `CERT_NOT_FOUND` (`404`, `.NET`), `UNAUTHORIZED_CERTIFICATE_ACCESS` (`403`, `.NET`), `CERT_ALREADY_REVOKED` (`400`, `.NET`), `INVALID_REVOCATION_TIMESTAMP` (`400`, `.NET`).
* Bổ sung mã lỗi mới (đồng bộ 3 nơi: `QuickSignDomainErrorCodes.cs`, `docs/error_codes.md`, `src/web/src/locales/{vi,en}/errors.json`):
  * `CERT_DEFAULT_MUST_NOT_EXPIRE` (`400`, `.NET`): Chỉ chứng thư không hết hạn (`neverExpires = true`) mới được đặt làm mặc định.
  * `CERT_DEFAULT_CANNOT_REVOKE` (`400`, `.NET`): Không thể thu hồi trực tiếp chứng thư mặc định; vui lòng dùng tính năng Xoay vòng (Rotate) hoặc chuyển chứng thư không hết hạn khác làm mặc định trước.
  * `CERT_NOT_DEFAULT` (`400`, `.NET`): Thao tác xoay vòng mặc định chỉ áp dụng cho chứng thư đang là mặc định.

---

## 5. Performance & Background Offloading
* **An toàn Unique Index trong PostgreSQL**: Mọi thao tác chuyển/xoay vòng `is_default` (`SetDefaultCertificateAsync`, `IssueCertificateAsync`, `RotateDefaultCertificateAsync`) bắt buộc chạy trong **1 database transaction** (`IUnitOfWork.ExecuteInTransactionAsync`) và **flush bước gỡ `is_default = false` trước** rồi mới bật `is_default = true` để không bao giờ gặp lỗi `23505`.
* **Auto-Provisioning nhẹ & an toàn đồng thời**: Kiểm tra nhanh bằng truy vấn chỉ số `FindDefaultActiveByUserIdAsync` (hit index `(user_id)`), chỉ gọi gRPC tạo khóa đúng 1 lần duy nhất cho mỗi user; nếu 2 request song song va chạm `23505`, tự cleanup key dư trên Vault và đọc lại chứng thư đã tạo.
* **Cache Invalidation & Vault Purge**: Sau khi `Rotate`/`Revoke`, gọi `_cacheService.RemoveAsync($"cert:{oldId}")` và best-effort xóa private key đã thu hồi trên Vault (không chặn hoặc làm rollback DB nếu Vault tạm bận).
* **Tối ưu Read-Only (`AGENT.md` §5.3)**: Các truy vấn chỉ đọc mới dùng `.AsNoTracking()`.

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái file plan từ `DRAFT` $\rightarrow$ `APPROVED` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (`.NET` Domain & EF Core):** Cập nhật `QuickSignDomainErrorCodes`, `CertificateConsts`, `Certificate`, `ICertificateManager`, `CertificateManager`, `ICertificateRepository`, `IUnitOfWork`, `CertificateConfiguration`, `EfCoreCertificateRepository`, `EfCoreUnitOfWork`; tạo & áp dụng migration `AddCertificateIsDefaultAndNeverExpires`.
- [ ] **Bước 2 (`.NET` Application & HttpApi):** Cập nhật/tạo DTOs, AutoMapper, triển khai `EnsureDefaultCertificateAsync`, `SetDefaultCertificateAsync`, `RotateDefaultCertificateAsync`, cập nhật `IssueCertificateAsync`, `RevokeCertificateAsync`, `AuthAppService`, `ApiKeyAppService`, `AdminAppService`, và `CertificatesController`.
- [ ] **Bước 3 (`.NET` Tests & Build):** Bổ sung đầy đủ unit tests trong `CertificateTests` & `CertificateAppServiceTests`; chạy `dotnet build -c Release -m:1` & `dotnet test -c Release -m:1 --no-build`.
- [ ] **Bước 4 (`Go` Crypto Engine):** Cập nhật `signing.go`, `verification.go`, `pgx_repository.go`, `sign_handler.go`, `signing_service.go`, `verification_service.go`, và unit/integration tests; chạy `go vet ./...` & `go test -v ./tests/unit/... ./internal/...`.
- [ ] **Bước 5 (`Next.js` Web Portal):** Cập nhật types, `certificate.service.ts`, `certificates-manager.tsx` (badge, Rotate modal, NeverExpires toggle), `signing-studio.tsx`, `api-keys-manager.tsx`, và `locales/{vi,en}/*`; chạy `npm run typecheck`, `npm run test`, `npm run build`.
- [ ] **Bước 6 (Docs & Handover):** Cập nhật `docs/quicksign_api_specification.md`, `docs/error_codes.md`, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/` và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | User mới đăng nhập / mở `/certificates` lần đầu | `.NET` | Tự động cấp sẵn 1 chứng thư `IsDefault = true`, `NeverExpires = true`, `ExpiresAt = 9999-12-31T23:59:59Z` |
| **Happy Path** | User cấp thêm 1 chứng thư `NeverExpires = true` (B), sau đó gọi `PUT /certificates/{B}/set-default` | `.NET` | A thành `isDefault = false`, B thành `isDefault = true` trong 1 transaction không lỗi Unique Index |
| **Happy Path** | User bấm **Rotate Default Certificate** (`POST /certificates/{A}/rotate`) khi nghi lộ khóa (kể cả khi đang có 5/5 chứng thư ACTIVE) | `.NET` | Trong 1 transaction: A thành `REVOKED` + `isDefault = false`, cert mới C (`NeverExpires = true`, `isDefault = true`) được tạo thay thế; key cũ được best-effort purge khỏi Vault; bản ghi A vẫn giữ nguyên trong DB |
| **Happy Path** | Xác minh 2 tài liệu đã ký bởi chứng thư A sau khi A bị Rotate: Doc 1 ký trước `invalidatedFrom`, Doc 2 ký sau `invalidatedFrom` | `Go` | Doc 1 vẫn **`VALID`**; Doc 2 báo **`CERT_REVOKED`** |
| **Happy Path** | Gọi `POST /api/v1/sign/pdf` & `/json` bỏ trống `certificateId` bằng `X-API-Key` | `Go` | Ký bằng chứng thư `is_default = true` (`never_expires = true`) và lưu đúng `signed_documents.api_key_id` |
| **Edge / Boundary** | 2 request đồng thời kích hoạt `EnsureDefaultCertificateAsync` cho cùng 1 user mới | `.NET` | Chỉ 1 chứng thư mặc định tồn tại trong DB; request còn lại bắt `23505`, xóa key thừa trên Vault và trả về chứng thư đã tạo |
| **Edge / Boundary** | DB lỗi giữa chừng trong `RotateDefaultCertificateAsync` | `.NET` | Transaction rollback (chứng thư mặc định cũ không bị mất), key mới sinh trên Vault được xóa qua compensating transaction |
| **Edge / Boundary** | Admin gọi `RevokeAnyCertificateAsync` lên chứng thư mặc định của user (khẩn cấp) | `.NET` | Cho phép thu hồi; nếu user còn chứng thư `ACTIVE` + `NeverExpires` khác thì tự promote, ngược lại để trống để khóa ngay |
| **Security / Failure** | User gọi `PUT /certificates/{defaultId}/revoke` trực tiếp lên chứng thư mặc định | `.NET` | Trả `400 CERT_DEFAULT_CANNOT_REVOKE` |
| **Security / Failure** | User đặt chứng thư có thời hạn (`NeverExpires = false`) làm mặc định (qua `PUT /set-default` hoặc `POST /certificates` với `isDefault = true`) | `.NET` | Trả `400 CERT_DEFAULT_MUST_NOT_EXPIRE` |
| **Security / Failure** | User gọi `POST /rotate` lên chứng thư không phải mặc định hoặc của user khác | `.NET` | Trả `400 CERT_NOT_DEFAULT` hoặc `403 UNAUTHORIZED_CERTIFICATE_ACCESS` |
