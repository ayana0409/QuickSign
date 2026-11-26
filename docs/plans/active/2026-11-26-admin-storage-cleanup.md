# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## DỌN DẸP TỆP PDF ĐÃ KÝ CŨ TRÊN S3 DÀNH CHO QUẢN TRỊ VIÊN (`/admin/storage`)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-26-ADMIN-STORAGE-CLEANUP`
* **File Kế Hoạch:** `docs/plans/active/2026-11-26-admin-storage-cleanup.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa viết code ứng dụng)*
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Mở rộng `ISignedDocumentRepository` / `EfCoreSignedDocumentRepository` (thống kê lưu trữ, truy vấn ứng viên dọn dẹp, bulk clear `storage_path`), mở rộng `crypto_engine.proto` + `ICryptoEngineGrpcService` / `CryptoEngineGrpcService` (`DeleteSignedDocumentsAsync`), bổ sung 3 API trên `AdminController` & `IAdminAppService` / `AdminAppService` (`GET /api/v1/admin/storage/summary`, `POST /api/v1/admin/storage/cleanup/preview`, `POST /api/v1/admin/storage/cleanup`), và unit tests. **Không cần EF Core migration hay bảng DB mới.**
  - `src/crypto-engine/` — Mở rộng `DocumentStoragePort` (`DeleteSignedDocument`) và `S3StorageAdapter` (xóa object trên Garage S3, xem `NoSuchKey`/`404` là thành công idempotent), mở rộng gRPC `CryptoEngineService.DeleteSignedDocuments` (sinh lại `pb/crypto_engine*.pb.go`), và unit tests.
  - `src/web/` — Tạo trang `/admin/storage` (`AdminStorageManager`), thêm mục điều hướng vào `PortalShell`, mở rộng `admin.types.ts` & `admin.service.ts`, cập nhật `documents-list.tsx` (hiển thị trạng thái tinh tế *"Đã dọn tệp lưu trữ"* thay cho nút Tải về khi PDF có `storagePath == null`), cập nhật i18n `vi`/`en` và Vitest tests.
  - `docs/` — Cập nhật `docs/quicksign_api_specification.md` và `docs/error_codes.md`.

---

## 2. Mục Tiêu & Quyết Định Thiết Kế (Đã Thống Nhất Qua `/grill-me`)

1. **Bảo toàn 100% tính toàn vẹn xác minh (`/verify` & QR Code):**
   * Chỉ xóa tệp nhị phân PDF trên **Garage S3** và đặt `signed_documents.storage_path = NULL`.
   * **Giữ nguyên** toàn bộ bản ghi `signed_documents` (`document_code`, `original_hash`, `signed_hash`, `certificate_id`, `created_at`) và `verification_logs` trong PostgreSQL. Người nhận văn bản đã phát hành vẫn xác minh nguyên vẹn (`VALID`) bình thường.
   * Không tác động tới tài liệu `JSON/JWS` (vì JWS lưu trong `signature_value`, không lưu trên S3).
2. **Cơ chế vận hành On-Demand + Xem trước (Dry-Run):**
   * Quản trị viên bấm **Xem trước (Preview / Dry-Run)** để xem tổng số tệp PDF thỏa điều kiện, ngày tạo cũ nhất/mới nhất trong đợt dọn, và danh sách mẫu các tệp sẽ bị xóa (kèm `documentCode`, `documentName`, `userId`, `createdAt`).
   * Chỉ khi Admin xác nhận trong Modal xác nhận mới gọi API thực thi dọn dẹp.
3. **Tiêu chí lọc & Giới hạn an toàn mỗi đợt (Batch Safety):**
   * `olderThanDays` (bắt buộc, số nguyên từ `1` đến `3650` ngày; UI có preset nhanh `30 / 90 / 180 / 365` ngày + nhập tay).
   * `search` (tùy chọn, khớp không phân biệt hoa thường trên `user_id`, `document_code`, `document_name` — hỗ trợ dọn riêng 1 user test hoặc toàn hệ thống).
   * `maxBatchSize` (mặc định `200`, tối đa `500` tệp mỗi lần chạy để tránh timeout HTTP/gRPC; response trả về `remainingCount` nếu vẫn còn tệp thỏa điều kiện để Admin bấm dọn tiếp).
4. **Kiến trúc `.NET` $\xrightarrow{\text{gRPC}}$ `Go Crypto Engine` $\rightarrow$ Garage S3 (Xử lý Partial Failure an toàn):**
   * Toàn bộ cấu hình Garage S3 và `minio-go/v7` tiếp tục tập trung duy nhất tại Go Crypto Engine; `.NET` không phải nhân đôi biến môi trường `S3_*` hay thêm SDK mới.
   * Go nhận danh sách `storage_paths` qua gRPC `DeleteSignedDocuments`, xóa từng object trên S3 bằng worker pool giới hạn đồng thời (tối đa 8 goroutines) và trả về `deleted_paths` + `failed_paths` (lỗi `NoSuchKey`/`404` trên S3 được coi là **idempotent success** để DB dọn sạch `storage_path` mồ côi).
   * `.NET` **chỉ cập nhật `storage_path = NULL` trong PostgreSQL cho đúng các `documentId` có `storage_path` nằm trong `deleted_paths`**, đảm bảo không bao giờ mất tham chiếu của tệp chưa xóa được trên S3.
5. **Không tạo bảng DB mới:**
   * Hiển thị báo cáo kết quả chi tiết ngay sau khi dọn (`deletedCount`, `failedCount`, `remainingCount`, thời gian xử lý) và ghi structured log ở `.NET` (`ILogger<AdminAppService>`) kèm `AdminUserId`, bộ lọc và số lượng tệp đã dọn.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

### 3.1. Contract gRPC (`crypto_engine.proto`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Protobuf Schema | `[MODIFY]` | `src/management/src/QuickSign.Infrastructure/Cryptography/Protos/crypto_engine.proto` (và bản đồng bộ nếu có ở Go) | Bổ sung RPC `DeleteSignedDocuments (DeleteSignedDocumentsRequest) returns (DeleteSignedDocumentsResponse)` với `repeated string storage_paths` $\rightarrow$ `bool success`, `repeated string deleted_paths`, `repeated string failed_paths`, `string error_message` |
| Go Generated PB | `[MODIFY]` | `src/crypto-engine/pb/crypto_engine.pb.go`, `src/crypto-engine/pb/crypto_engine_grpc.pb.go` | Sinh lại mã Go gRPC từ `crypto_engine.proto` bằng `protoc` + `protoc-gen-go` + `protoc-gen-go-grpc` |

### 3.2. Backend `Go Crypto Engine` (`src/crypto-engine`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Outbound Port | `[MODIFY]` | `internal/core/ports/outbound.go` | Thêm `DeleteSignedDocument(ctx context.Context, storagePath string) error` vào `DocumentStoragePort` |
| S3 Adapter | `[MODIFY]` | `internal/adapters/outbound/s3_storage/s3_adapter.go` | Triển khai `DeleteSignedDocument` gọi `client.RemoveObject(...)`, kiểm tra path traversal (`..`), coi `NoSuchKey`/`404` là `nil` (idempotent) |
| gRPC Server & Main | `[MODIFY]` | `internal/adapters/inbound/grpc/crypto_grpc_server.go`, `cmd/server/main.go` | Inject `ports.DocumentStoragePort` (optional) vào `CryptoGrpcServer`, triển khai `DeleteSignedDocuments` (nếu storage nil trả `success=false`, chạy xóa song song có giới hạn 8 workers, trả rõ `DeletedPaths` & `FailedPaths`) |
| Tests (`Go`) | `[MODIFY]` | `tests/unit/grpc_server_test.go`, `tests/unit/signing_service_test.go` | Bổ sung mock `DeleteSignedDocument` và unit tests cho `DeleteSignedDocuments` (happy path, partial failure, storage chưa cấu hình) |

### 3.3. Backend `.NET Management Service` (`src/management`)

| Layer (Project) | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `QuickSign.Domain.Shared` | `[MODIFY]` | `QuickSignDomainErrorCodes.cs` | Bổ sung `STORAGE_CLEANUP_FAILED` (dùng khi S3 không khả dụng hoặc toàn bộ batch thất bại) |
| `QuickSign.Domain` | `[NEW]` / `[MODIFY]` | `Documents/StorageSummaryStats.cs`, `Documents/SignedDocument.cs`, `Repositories/ISignedDocumentRepository.cs` | Thêm record `StorageSummaryStats` (`TotalPdfDocuments`, `StoredPdfCount`, `PurgedPdfCount`, `OldestStoredAt`); thêm phương thức `ClearStoragePath()` trên `SignedDocument`; thêm 3 phương thức repository: `GetStorageSummaryAsync`, `GetCleanupCandidatesAsync(DateTimeOffset cutoffUtc, string? search, int limit)`, `CountCleanupCandidatesAsync(DateTimeOffset cutoffUtc, string? search)`, `ClearStoragePathsAsync(IReadOnlyCollection<Guid> documentIds)` |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Repositories/EfCoreSignedDocumentRepository.cs` | Triển khai truy vấn read-only `.AsNoTracking()` (chỉ chọn `DocType == Pdf && StoragePath != null && StoragePath != ""` và `CreatedAt <= cutoffUtc`), dùng `ExecuteUpdateAsync` (EF Core bulk update 1 câu SQL `UPDATE signed_documents SET storage_path = NULL WHERE id = ANY(...)`) để đạt hiệu năng tối ưu |
| `QuickSign.Infrastructure` | `[MODIFY]` | `Cryptography/CryptoEngineGrpcService.cs` | Triển khai `DeleteSignedDocumentsAsync(IReadOnlyCollection<string> storagePaths, CancellationToken)` gọi gRPC sang Go Crypto Engine |
| `QuickSign.Application.Contracts` | `[NEW]` / `[MODIFY]` | `DTOs/Admin/AdminStorageDtos.cs`, `Infrastructure/ICryptoEngineGrpcService.cs`, `Services/IAdminAppService.cs` | DTOs `AdminStorageSummaryDto`, `StorageCleanupPreviewRequestDto`, `StorageCleanupCandidateDto`, `StorageCleanupPreviewResponseDto`, `StorageCleanupExecuteResponseDto`; thêm `GetStorageSummaryAsync`, `PreviewStorageCleanupAsync`, `ExecuteStorageCleanupAsync` |
| `QuickSign.Application` | `[MODIFY]` | `Services/AdminAppService.cs` | Triển khai 3 method với `EnsureAdmin()`, validate `olderThanDays` (`1..3650`) & `maxBatchSize` (`1..500`), gọi gRPC batch xóa S3, chỉ clear `storage_path` cho các bản ghi xóa S3 thành công, ghi log audit |
| `QuickSign.HttpApi` | `[MODIFY]` | `Controllers/AdminController.cs` | Expose `GET /api/v1/admin/storage/summary`, `POST /api/v1/admin/storage/cleanup/preview`, `POST /api/v1/admin/storage/cleanup` |
| Tests (`.NET`) | `[MODIFY]` | `QuickSign.Application.Tests/Admin/AdminAppServiceTests.cs` | Bổ sung tests cho summary, preview dry-run, execute cleanup (happy path, partial failure chỉ clear DB cho tệp xóa S3 thành công, invalid `olderThanDays`, non-admin `403`) |

### 3.4. Frontend `Next.js Web Portal` (`src/web`)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Types & Service | `[MODIFY]` | `src/features/admin/types/admin.types.ts`, `src/services/admin.service.ts` | Thêm types & API client `getStorageSummary()`, `previewStorageCleanup(input)`, `executeStorageCleanup(input)` |
| Admin UI & Nav | `[NEW]` / `[MODIFY]` | `src/app/(admin)/admin/storage/page.tsx`, `src/features/admin/components/admin-storage-manager.tsx`, `src/components/layout/portal-shell.tsx` | Trang `/admin/storage` gồm 3 KPI thẻ lưu trữ, bộ lọc `olderThanDays` (preset 30/90/180/365 + nhập tay) & `search`, nút **Xem trước (Dry-Run)**, bảng danh sách mẫu, nút **Dọn tệp trên S3** mở Modal xác nhận, và banner báo cáo kết quả sau khi chạy; thêm mục **Quản lý lưu trữ** vào `PortalShell` cho Admin |
| User Documents UI | `[MODIFY]` | `src/features/documents/components/documents-list.tsx` | Khi tài liệu là `PDF` (`docType === 1`) và `!doc.storagePath`: ẩn nút Tải về, hiển thị nhãn tinh tế *"Đã dọn tệp lưu trữ"* để người dùng hiểu rõ file vẫn xác minh bình thường |
| i18n & Tests | `[MODIFY]` / `[NEW]` | `src/locales/{vi,en}/admin.json`, `src/locales/{vi,en}/dashboard.json`, `src/locales/{vi,en}/errors.json`, `tests/admin-service.test.ts` | Dịch 100% nhãn tự nhiên VI/EN, mã lỗi `STORAGE_CLEANUP_FAILED`, và bổ sung Vitest cho `adminService` storage APIs |

### 3.5. Tài Liệu (`docs/`)
* `[MODIFY]` `docs/quicksign_api_specification.md`: Đặc tả 3 endpoint `/api/v1/admin/storage/*`.
* `[MODIFY]` `docs/error_codes.md`: Đăng ký `STORAGE_CLEANUP_FAILED`.

---

## 4. Error Codes Impact

| Error Code | HTTP Status | Origin Service | Technical Description | Vietnamese UI Message (`vi`) | English UI Message (`en`) |
| :--- | :---: | :---: | :--- | :--- | :--- |
| `STORAGE_CLEANUP_FAILED` | `502` / `503` | `.NET` / `Go` | S3 storage adapter unavailable or cleanup batch failed | Không thể thực hiện dọn tệp lưu trữ trên S3 lúc này. Vui lòng thử lại sau. | Unable to clean up stored PDF files from S3 right now. Please try again later. |

*(Tái sử dụng `FORBIDDEN_ACCESS` (403) và `INVALID_PAYLOAD` (400) cho kiểm tra quyền Admin và tham số lọc.)*

---

## 5. Performance & Background Offloading
* **Bulk Update SQL (1 Round-Trip):** Sử dụng `ExecuteUpdateAsync` của EF Core (`SET storage_path = NULL WHERE id = ANY(@ids)`) thay vì load từng entity vào ChangeTracker.
* **Batch Size & Concurrency Cap:** Mỗi lượt dọn giới hạn tối đa `500` tệp (mặc định `200`), Go xóa song song trên S3 với tối đa `8` goroutines để vừa nhanh (vài trăm ms–vài giây) vừa không làm nghẽn Garage S3 hoặc timeout HTTP.
* **Idempotency:** Xóa đối tượng không còn tồn tại trên S3 (`NoSuchKey` / `404`) được tính là thành công để DB tự dọn sạch `storage_path` mồ côi.

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái file plan từ `DRAFT` $\rightarrow$ `APPROVED` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (Protobuf & `Go` Crypto Engine):** Cập nhật `crypto_engine.proto`, sinh lại `pb/crypto_engine*.pb.go`, triển khai `S3StorageAdapter.DeleteSignedDocument`, `CryptoGrpcServer.DeleteSignedDocuments`, wiring tại `cmd/server/main.go`, và chạy `go vet ./...` + `go test -v ./internal/... ./tests/unit/...`.
- [ ] **Bước 2 (`.NET` Domain, EF Core & Infrastructure):** Bổ sung `STORAGE_CLEANUP_FAILED`, `StorageSummaryStats`, `SignedDocument.ClearStoragePath()`, mở rộng `ISignedDocumentRepository` / `EfCoreSignedDocumentRepository`, và triển khai `CryptoEngineGrpcService.DeleteSignedDocumentsAsync`.
- [ ] **Bước 3 (`.NET` Application, HttpApi & Tests):** Tạo `AdminStorageDtos`, cập nhật `IAdminAppService`, `AdminAppService`, `AdminController`, bổ sung unit tests trong `AdminAppServiceTests`; chạy `dotnet build -c Release -m:1` & `dotnet test -c Release -m:1 --no-build`.
- [ ] **Bước 4 (`Next.js` Web Portal):** Cập nhật `admin.types.ts`, `admin.service.ts`, tạo `/admin/storage` & `AdminStorageManager`, cập nhật `PortalShell`, `documents-list.tsx`, i18n `vi`/`en`, và `tests/admin-service.test.ts`; chạy `npm run typecheck`, `npm run test`, `npm run build`.
- [ ] **Bước 5 (Docs & Handover):** Cập nhật `docs/quicksign_api_specification.md`, `docs/error_codes.md`, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/` và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | Admin gọi `GET /api/v1/admin/storage/summary` | `.NET` | Trả đúng tổng PDF đang lưu trên S3, tổng PDF đã dọn, và mốc `oldestStoredAt` |
| **Happy Path** | Admin chạy Dry-Run `POST /api/v1/admin/storage/cleanup/preview` với `olderThanDays = 90` | `.NET` | Trả số tệp khớp + danh sách mẫu, **không** gọi gRPC xóa S3 hay sửa DB |
| **Happy Path** | Admin xác nhận chạy `POST /api/v1/admin/storage/cleanup` | `.NET` & `Go` | Go xóa object trên Garage S3, `.NET` set `storage_path = NULL`, giữ nguyên bản ghi & hash trong PostgreSQL |
| **Happy Path** | Sau khi dọn S3, người dùng tải tệp PDF gốc lên `/verify` hoặc quét mã QR | `Go` | Vẫn xác minh **`VALID`** bình thường; trên `/documents` không còn hiện nút Tải về lỗi 404 mà hiện nhãn đã dọn |
| **Edge / Boundary** | Partial failure: 2/3 tệp xóa S3 thành công, 1 tệp lỗi mạng S3 | `.NET` & `Go` | Chỉ 2 bản ghi thành công bị set `storage_path = NULL`; bản ghi lỗi giữ nguyên `storage_path` để thử lại |
| **Edge / Boundary** | Tệp không còn trên S3 (`NoSuchKey` / `404`) nhưng DB vẫn còn `storage_path` | `Go` & `.NET` | Coi là xóa thành công (idempotent) và dọn sạch `storage_path` trong DB |
| **Security / Failure** | User thường gọi `/api/v1/admin/storage/*` hoặc truyền `olderThanDays = 0` | `.NET` | Trả `403 FORBIDDEN_ACCESS` hoặc `400 INVALID_PAYLOAD` |
