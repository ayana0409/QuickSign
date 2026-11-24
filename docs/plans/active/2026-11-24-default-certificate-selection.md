# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## CƠ CHẾ CHỌN CHỨNG THƯ (EXPLICIT `certificateId` & DEFAULT CERTIFICATE) + AUDIT `api_key_id`

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-24-DEFAULT-CERTIFICATE-SELECTION`
* **File Kế Hoạch:** `docs/plans/active/2026-11-24-default-certificate-selection.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa viết code ứng dụng)*
* **Thứ Tự Ưu Tiên:** Nên triển khai **trước** `2026-11-24-signing-appearance-and-paper-size.md`.
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Bổ sung `IsDefault` trên Domain Entity `Certificate`, Partial Unique Index trên PostgreSQL, EF Core Migration `AddCertificateIsDefault` (+ data backfill), API `PUT /api/v1/certificates/{id}/set-default`, tự động chuyển default khi thu hồi, và unit tests.
  - `src/crypto-engine/` — Cập nhật câu truy vấn `GetActiveCertificate` ưu tiên `is_default DESC, created_at DESC`, thêm `ApiKeyID *string` vào `SignPdfInput`/`SignJsonInput` và truyền từ `SignHandler` xuống `SigningService` để ghi nhận vào `signed_documents.api_key_id`.
  - `src/web/` — Cập nhật `certificate.types.ts`, `certificate.service.ts`, badge/nút **Đặt làm mặc định** trong `certificates-manager.tsx`, dropdown chọn chứng thư mặc định trong `signing-studio.tsx`, ghi chú ngắn trong `api-keys-manager.tsx`, và i18n `vi`/`en`.
  - `docs/` — Cập nhật `docs/quicksign_api_specification.md` và `docs/error_codes.md`.

---

## 2. Mục Tiêu & Quyết Định Thiết Kế

1. **Giữ sạch `api_keys`:** API Key chỉ phục vụ xác thực và kiểm soát `Scopes` (`sign`, `verify`). Không thêm `certificate_id` bắt buộc vào luồng tạo API Key.
2. **Mỗi người dùng có tối đa 1 chứng thư mặc định đang `ACTIVE`:** Quản lý bằng cột `is_default` trên bảng `certificates`, kết hợp PostgreSQL Partial Unique Index (`WHERE is_default = true AND status = 'ACTIVE'`) để chống race condition ở tầng cơ sở dữ liệu.
3. **Thứ tự ưu tiên chọn chứng thư khi ký (`POST /api/v1/sign/pdf` & `POST /api/v1/sign/json`):**
   * Nếu caller truyền `certificateId` tường minh $\rightarrow$ dùng chính xác chứng thư đó (kiểm tra ownership, `ACTIVE`, và `expires_at > NOW()`).
   * Nếu caller bỏ trống `certificateId` $\rightarrow$ ưu tiên chứng thư `ACTIVE` còn hạn có `is_default = TRUE`; nếu chưa có thì fallback về chứng thư `ACTIVE` còn hạn mới nhất (`created_at DESC`).
4. **Hoàn thiện Audit `api_key_id`:** Đọc `ApiKeyIDContextKey` (kiểu `string`) đã gắn sẵn tại `auth_middleware.go` và lưu xuống `signed_documents.api_key_id` khi giao dịch ký gọi bằng `X-API-Key`.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

### 3.1. Backend `.NET Management Service` (`src/management`)

| Layer (Project) | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `QuickSign.Domain.Shared` | `[MODIFY]` | `QuickSignDomainErrorCodes.cs` | Kiểm tra/tái sử dụng `CERT_INACTIVE` (và bổ sung `CERT_EXPIRED` nếu cần tách rõ lỗi đặt mặc định chứng thư đã hết hạn) |
| `QuickSign.Domain` | `[MODIFY]` | `Certificates/Certificate.cs` | Thêm `bool IsDefault`, constructor nhận `bool isDefault = false`, phương thức `MarkAsDefault()` (chặn nếu `Status != Active` hoặc `ExpiresAt <= UtcNow`), `UnmarkAsDefault()`, và tự unset `IsDefault = false` trong `Revoke(...)` |
| `QuickSign.Domain` | `[MODIFY]` | `Certificates/ICertificateManager.cs`, `Certificates/CertificateManager.cs` | Cho phép truyền `bool isDefault = false` khi khởi tạo `Certificate` |
| `QuickSign.Domain` | `[MODIFY]` | `Repositories/ICertificateRepository.cs` | Bổ sung `FindDefaultActiveByUserIdAsync(string userId, CancellationToken)` (không lọc `ExpiresAt` để còn gỡ cờ chứng thư cũ quá hạn), `HasAnyActiveCertificateAsync(string userId, CancellationToken)`, `FindLatestActiveByUserIdAsync(string userId, Guid? excludeCertificateId, CancellationToken)` |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Configurations/CertificateConfiguration.cs`, `Repositories/EfCoreCertificateRepository.cs` | Map cột `is_default` (`default false`, `NOT NULL`), tạo Partial Unique Index `uq_certificates_user_default` (`WHERE is_default = true AND status = 'ACTIVE'`), triển khai 3 phương thức repository |
| `QuickSign.EntityFrameworkCore` | `[NEW]` | `Migrations/<Timestamp>_AddCertificateIsDefault.cs` | Migration thêm cột `is_default`, Partial Unique Index, và SQL backfill set `is_default = true` cho chứng thư `ACTIVE` mới nhất của mỗi user hiện có |
| `QuickSign.Application.Contracts` | `[MODIFY]` | `DTOs/Certificates/IssueCertificateRequestDto.cs`, `CertificateResponseDto.cs`, `Services/ICertificateAppService.cs` | Thêm `bool? IsDefault` vào request cấp phát, `bool IsDefault` vào response DTO, thêm `SetDefaultCertificateAsync(Guid certificateId, CancellationToken)` |
| `QuickSign.Application` | `[MODIFY]` | `Services/CertificateAppService.cs`, `Mappings/QuickSignApplicationAutoMapperProfile.cs` | Cập nhật `IssueCertificateAsync` (tự động set default cho chứng thư đầu tiên; gỡ default cũ trước khi chèn nếu `IsDefault == true`), triển khai `SetDefaultCertificateAsync` (idempotent, đảm bảo flush bước gỡ default cũ trước khi bật default mới trong cùng transaction), cập nhật `RevokeCertificateAsync` (tự động chuyển default sang chứng thư `ACTIVE` còn hạn mới nhất còn lại — tự áp dụng cho cả User và Admin vì `AdminAppService` delegate qua đây) |
| `QuickSign.HttpApi` | `[MODIFY]` | `Controllers/CertificatesController.cs` | Bổ sung endpoint `PUT /api/v1/certificates/{id:guid}/set-default` trả `200 OK` + `CertificateResponseDto` |
| Tests (`.NET`) | `[MODIFY]` | `QuickSign.Domain.Tests/Certificates/CertificateTests.cs`, `QuickSign.Application.Tests/Certificates/CertificateAppServiceTests.cs` | Bổ sung unit tests cho `MarkAsDefault`, `UnmarkAsDefault`, `Revoke` unset default, tự gán default chứng thư đầu tiên, đổi default, và auto-promote khi thu hồi |

### 3.2. Backend `Go Crypto Engine` (`src/crypto-engine`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Domain | `[MODIFY]` | `internal/core/domain/signing.go`, `internal/core/domain/verification.go` | Thêm `ApiKeyID *string` vào `SignPdfInput` & `SignJsonInput`; thêm `IsDefault bool` vào `CertificateEntity` |
| Postgres Adapter | `[MODIFY]` | `internal/adapters/outbound/postgres/pgx_repository.go` | Đọc thêm cột `is_default` trong `GetActiveCertificate`; nhánh `certId == nil` sắp xếp `ORDER BY is_default DESC, created_at DESC LIMIT 1` (vẫn giữ điều kiện `status = 'ACTIVE' AND expires_at > NOW()`) |
| HTTP Handler & Service | `[MODIFY]` | `internal/adapters/inbound/http/sign_handler.go`, `internal/core/services/signing_service.go` | Đọc `ApiKeyIDContextKey` từ `r.Context()` gán vào `SignPdfInput.ApiKeyID` / `SignJsonInput.ApiKeyID`, và truyền `ApiKeyID: input.ApiKeyID` khi tạo `SignedDocumentEntity` |
| Tests (`Go`) | `[MODIFY]` | `tests/unit/signing_service_test.go`, `tests/integration/http_signing_verification_integration_test.go` | Test lưu `ApiKeyID`, test thứ tự ưu tiên chọn `certificateId` tường minh vs `is_default` vs chứng thư mới nhất |

### 3.3. Frontend `Next.js Web Portal` (`src/web`)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Types & Service | `[MODIFY]` | `src/features/certificates/types/certificate.types.ts`, `src/services/certificate.service.ts` | Thêm `isDefault: boolean` vào `CertificateResponseDto`, `isDefault?: boolean` vào `IssueCertificateRequestDto`, thêm `setDefaultCertificate(id)` |
| UI Components | `[MODIFY]` | `src/features/certificates/components/certificates-manager.tsx`, `src/features/signing/components/signing-studio.tsx`, `src/features/api-keys/components/api-keys-manager.tsx` | Badge **Mặc định** + nút **Đặt làm mặc định** + checkbox trong modal cấp chứng thư; option **Dùng chứng thư mặc định** & nhãn `(Mặc định)` ở `/sign`; ghi chú ngắn về `certificateId` tùy chọn ở `/api-keys` |
| i18n (`vi` & `en`) | `[MODIFY]` | `src/locales/{vi,en}/dashboard.json`, `src/locales/{vi,en}/errors.json` | Bổ sung nhãn tự nhiên cho trạng thái mặc định và mã lỗi mới (nếu có) |

### 3.4. Tài Liệu (`docs/`)
* `[MODIFY]` `docs/quicksign_api_specification.md`: Đặc tả `PUT /api/v1/certificates/{id}/set-default` và trường `isDefault`.
* `[MODIFY]` `docs/error_codes.md`: Đăng ký mã lỗi `CERT_EXPIRED` (nếu bổ sung mới).

---

## 4. Error Codes Impact
* Tái sử dụng mã lỗi đã có trong `docs/error_codes.md`:
  * `CERT_INACTIVE` (`400`, `.NET`): Không thể đặt chứng thư không ở trạng thái hoạt động làm mặc định.
  * `CERT_NOT_FOUND` (`404`, `.NET`), `UNAUTHORIZED_CERTIFICATE_ACCESS` (`403`, `.NET`).
* Bổ sung mới (nếu tách riêng trường hợp hết hạn ngoài lúc ký):
  * `CERT_EXPIRED` (`400`, `.NET`): Chứng thư số đã hết hạn hiệu lực — cần đồng bộ `QuickSignDomainErrorCodes.cs`, `docs/error_codes.md`, `src/web/src/locales/{vi,en}/errors.json`.

---

## 5. Performance & Background Offloading
* **An toàn Unique Index trong PostgreSQL**: Khi chuyển `is_default` từ chứng thư cũ sang chứng thư mới trong `SetDefaultCertificateAsync` / `IssueCertificateAsync`, bắt buộc thực thi trong **1 database transaction** và **flush thao tác gỡ `is_default = false` trước** (hoặc dùng 1 truy vấn SQL nguyên tử) để không bao giờ vướng lỗi `23505` do thứ tự `UPDATE` của EF Core.
* **Tối ưu truy vấn Read-Only (`AGENT.md` §5.3)**: `HasAnyActiveCertificateAsync` dùng `AnyAsync(...)` và các truy vấn đọc trên `EfCoreCertificateRepository` dùng `.AsNoTracking()`.
* **Cache Invalidation**: Gọi `_cacheService.RemoveAsync($"cert:{id}")` sau khi cập nhật trạng thái/cờ mặc định (nếu có cache theo `certId`).
* **Background Offloading**: Không phát sinh thêm tác vụ nền mới.

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái file plan từ `DRAFT` $\rightarrow$ `APPROVED` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (`.NET` Domain & EF Core):** Cập nhật `Certificate`, `CertificateManager`, `ICertificateRepository`, `CertificateConfiguration`, `EfCoreCertificateRepository`, tạo & áp dụng migration `AddCertificateIsDefault` (kèm data backfill).
- [ ] **Bước 2 (`.NET` Application & HttpApi):** Cập nhật DTOs, AutoMapper, `CertificateAppService` (`IssueCertificateAsync`, `SetDefaultCertificateAsync`, `RevokeCertificateAsync`) và `CertificatesController` (`PUT /set-default`).
- [ ] **Bước 3 (`.NET` Tests & Build):** Bổ sung tests trong `CertificateTests` & `CertificateAppServiceTests`; chạy `dotnet build -c Release` & `dotnet test`.
- [ ] **Bước 4 (`Go` Crypto Engine):** Cập nhật `signing.go`, `verification.go`, `pgx_repository.go` (`ORDER BY is_default DESC, created_at DESC`), `sign_handler.go` & `signing_service.go` (`ApiKeyID`); chạy `go vet ./...` & `go test -v ./tests/unit/... ./internal/...`.
- [ ] **Bước 5 (`Next.js` Web Portal):** Cập nhật types, `certificate.service.ts`, `certificates-manager.tsx`, `signing-studio.tsx`, `api-keys-manager.tsx`, và `locales/{vi,en}/*`; chạy `npm run typecheck`, `npm run test`, `npm run build`.
- [ ] **Bước 6 (Docs & Handover):** Cập nhật `docs/quicksign_api_specification.md`, `docs/error_codes.md`, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/` và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | User cấp chứng thư `ACTIVE` đầu tiên (không truyền `isDefault`) | `.NET` | Tự động gắn `isDefault = true` |
| **Happy Path** | User có 2 chứng thư `ACTIVE` (A default, B không default), gọi `PUT /certificates/{B}/set-default` | `.NET` | A thành `isDefault = false`, B thành `isDefault = true` trong 1 transaction không lỗi Unique Index |
| **Happy Path** | Gọi `POST /api/v1/sign/pdf` & `/json` bỏ trống `certificateId` khi A cũ hơn (`is_default = true`), B mới hơn (`is_default = false`) | `Go` | Ký bằng chứng thư A |
| **Happy Path** | Gọi ký có truyền tường minh `certificateId = B` | `Go` | Ký bằng đúng chứng thư B |
| **Happy Path** | Gọi ký bằng `X-API-Key` hợp lệ | `Go` | Bảng `signed_documents` lưu đúng `api_key_id` tương ứng |
| **Edge / Boundary** | Thu hồi chứng thư đang là `isDefault = true` khi user vẫn còn chứng thư `ACTIVE` khác | `.NET` | Chứng thư bị thu hồi mất cờ `isDefault`, chứng thư `ACTIVE` còn hạn mới nhất tự động được nâng lên `isDefault = true` |
| **Edge / Boundary** | Chứng thư default A bị hết hạn theo thời gian (`expires_at < NOW()`) trong khi chứng thư B còn hạn | `Go` & `.NET` | Go tự fallback sang B còn hạn; `.NET` khi user đặt B làm default vẫn gỡ được cờ ở A mà không lỗi Unique Index |
| **Edge / Boundary** | Gọi `PUT /set-default` lên chứng thư vốn đã là mặc định | `.NET` | Idempotent — trả `200 OK` không lỗi |
| **Security / Failure** | Đặt chứng thư đã `REVOKED` hoặc hết hạn làm mặc định | `.NET` | Trả `400` (`CERT_INACTIVE` / `CERT_EXPIRED`) |
| **Security / Failure** | User A gọi `PUT /set-default` lên chứng thư của User B | `.NET` | Trả `403 UNAUTHORIZED_CERTIFICATE_ACCESS` |
