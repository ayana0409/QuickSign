# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## DỌN DẸP TỆP PDF ĐÃ KÝ CŨ CHẠY NỀN DÀNH CHO QUẢN TRỊ VIÊN (`/admin/storage`)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-26-ADMIN-STORAGE-CLEANUP`
* **File Kế Hoạch:** `docs/plans/active/2026-11-26-admin-storage-cleanup.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã triển khai & kiểm chứng đầy đủ trên Go, .NET và Next.js)*
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Mở rộng `ISignedDocumentRepository` / `EfCoreSignedDocumentRepository`, mở rộng `crypto_engine.proto` + `CryptoEngineGrpcService` (`DeleteSignedDocumentsAsync`), xây dựng **Background Worker (`StorageCleanupBackgroundService` + Bounded `Channel` + Job Status trên Redis/In-Memory)** chạy dọn nền theo từng **Micro-Batch Transaction (20 tệp/batch)** với cơ chế **Retry DB commit 3 lần + Idempotent Reconciliation**, mở 4 API trên `AdminController` (`GET /storage/summary`, `POST /storage/cleanup/preview`, `POST /storage/cleanup` trả **`202 Accepted`** ngay lập tức, `GET /storage/cleanup/jobs/{jobId}`), và unit tests. **Không cần EF Core migration hay bảng DB mới.**
  - `src/crypto-engine/` — Mở rộng `DocumentStoragePort` (`DeleteSignedDocument`) và `S3StorageAdapter` (xóa object trên Garage S3, xem `NoSuchKey`/`404` là thành công idempotent), mở rộng gRPC `CryptoEngineService.DeleteSignedDocuments` (sinh lại `pb/crypto_engine*.pb.go`), và unit tests.
  - `src/web/` — Tạo trang `/admin/storage` (`AdminStorageManager` với thanh tiến độ real-time polling mỗi `1.5s`, tự khôi phục tiến độ nếu F5), thêm mục điều hướng vào `PortalShell`, mở rộng `admin.types.ts` & `admin.service.ts`, cập nhật `documents-list.tsx` (hiển thị nhãn *"Đã dọn tệp lưu trữ"* khi PDF có `storagePath == null`), cập nhật i18n `vi`/`en` và Vitest tests.
  - `docs/` — Cập nhật `docs/quicksign_api_specification.md` và `docs/error_codes.md`.

---

## 2. Mục Tiêu & Kiến Trúc Đảm Bảo Tính Nhất Quán (S3 + PostgreSQL)

### 2.1. Phân Tích Bài Toán Distributed Transaction (S3 vs PostgreSQL)
* **Giới hạn vật lý của S3:** PostgreSQL hỗ trợ ACID transaction (`BEGIN / COMMIT / ROLLBACK`), nhưng **Garage S3 (Object Storage HTTP) không hỗ trợ 2-Phase Commit và không thể rollback sau khi `DeleteObject` thành công**.
* **Nguyên tắc bất biến được cưỡng chế:**
  1. **Chỉ xóa tệp nhị phân PDF trên S3** và set `signed_documents.storage_path = NULL` — **giữ nguyên 100%** bản ghi `signed_documents` (`document_code`, `original_hash`, `signed_hash`, `certificate_id`) và `verification_logs` để `/verify` và quét QR luôn hoạt động bình thường.
  2. **Xóa được trên S3 mới cập nhật DB; không xóa được trên S3 thì bỏ qua:** Go Crypto Engine trả về tường minh `deleted_paths[]` và `failed_paths[]`; `.NET` chỉ cập nhật `storage_path = NULL` trong PostgreSQL cho đúng các bản ghi có `storage_path` nằm trong `deleted_paths[]`. Mọi bản ghi thuộc `failed_paths[]` bị bỏ qua hoàn toàn (giữ nguyên `storage_path`).
  3. **Xử lý trường hợp "Lỡ xóa S3 thành công nhưng KHÔNG cập nhật DB được":**
     * **Lớp 1 — Micro-Batch Transaction (20 tệp/lượt):** Thay vì xóa hàng trăm file S3 rồi mới update DB một cục (tăng bán kính ảnh hưởng nếu DB lỗi), worker xử lý từng **micro-batch nhỏ 20 tệp** liên tiếp. Trong mỗi micro-batch, bước cập nhật DB chạy gọn trong **1 PostgreSQL Transaction** (`IUnitOfWork.ExecuteInTransactionAsync` + `ExecuteUpdateAsync`).
     * **Lớp 2 — Retry Commit DB tức thời (3 lần Exponential Backoff: `500ms` $\rightarrow$ `1000ms` $\rightarrow$ `2000ms`):** Nếu DB chỉ chập chờn ngắn ngay sau khi S3 vừa xóa xong 20 tệp, worker tự thử lại transaction update DB tối đa 3 lần trước khi ghi nhận lỗi.
     * **Lớp 3 — Tự chữa lành (Idempotent Self-Healing Reconciliation):** Nếu DB vẫn không thể ghi sau 3 lần retry, transaction rollback (DB vẫn giữ `storage_path` cũ), worker cộng dồn `dbSyncPendingCount`, đánh dấu job `COMPLETED_WITH_WARNINGS` và ghi rõ danh sách `DocumentIds` vào structured log. Vì `S3StorageAdapter.DeleteSignedDocument` coi lỗi `NoSuchKey`/`404` là **thành công idempotent**, nên ở lần chạy dọn kế tiếp sau khi DB hồi phục, các bản ghi đó sẽ tự động được S3 xác nhận đã xóa và DB tự cập nhật `storage_path = NULL` sạch sẽ (Eventual Consistency) mà không bao giờ làm hỏng `/verify`!

### 2.2. Kiến Trúc Chạy Nền & Phản Hồi Tức Thì (`202 Accepted`)
* **Không chặn HTTP Request (`AGENT.md` §5.4):**
  * Khi Admin bấm xác nhận dọn trên `/admin/storage`, `POST /api/v1/admin/storage/cleanup` chỉ validate tham số (`olderThanDays: 1..3650`, `search`), kiểm tra không có job nào đang chạy, tạo `jobId`, lưu trạng thái `QUEUED` vào Redis (`ICacheService`, TTL 24h, kèm fallback in-memory nếu Redis tạm bận), đẩy vào **Bounded `Channel<StorageCleanupWorkItem>`**, và **trả về ngay `202 Accepted`** trong `< 50ms`.
* **Single-Worker chống Race Condition:**
  * `StorageCleanupBackgroundService` (`BackgroundService` của ASP.NET Core) tiêu thụ tuần tự từng job một. Nếu Admin bấm dọn lần 2 khi job trước vẫn đang `QUEUED`/`RUNNING` $\rightarrow$ trả `409 STORAGE_CLEANUP_ALREADY_RUNNING` (kèm `activeJobId` trong `details`) để UI tự động gắn vào theo dõi tiến độ job đang chạy.
* **Theo dõi tiến độ Real-Time:**
  * Sau mỗi micro-batch 20 tệp, worker cập nhật trạng thái (`processedCount`, `deletedCount`, `failedCount`, `dbSyncPendingCount`) vào Redis.
  * Frontend poll `GET /api/v1/admin/storage/cleanup/jobs/{jobId}` mỗi `1.5s` và tự động dừng khi trạng thái là `COMPLETED`, `COMPLETED_WITH_WARNINGS`, hoặc `FAILED`. Nếu Admin F5 trang, `GET /api/v1/admin/storage/summary` trả kèm `activeJob` / `lastJob` để tự khôi phục thanh tiến độ.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

### 3.1. Contract gRPC (`crypto_engine.proto`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Protobuf Schema | `[MODIFY]` | `src/management/src/QuickSign.Infrastructure/Cryptography/Protos/crypto_engine.proto` | Bổ sung RPC `DeleteSignedDocuments (DeleteSignedDocumentsRequest) returns (DeleteSignedDocumentsResponse)` với `repeated string storage_paths` $\rightarrow$ `bool success`, `repeated string deleted_paths`, `repeated string failed_paths`, `string error_message` |
| Go Generated PB | `[MODIFY]` | `src/crypto-engine/pb/crypto_engine.pb.go`, `src/crypto-engine/pb/crypto_engine_grpc.pb.go` | Sinh lại mã Go gRPC từ `crypto_engine.proto` |

### 3.2. Backend `Go Crypto Engine` (`src/crypto-engine`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Outbound Port | `[MODIFY]` | `internal/core/ports/outbound.go` | Thêm `DeleteSignedDocument(ctx context.Context, storagePath string) error` vào `DocumentStoragePort` |
| S3 Adapter | `[MODIFY]` | `internal/adapters/outbound/s3_storage/s3_adapter.go` | Triển khai `DeleteSignedDocument` dùng `client.RemoveObject`, kiểm tra path traversal (`..`), coi `NoSuchKey`/`404` là `nil` (idempotent) |
| gRPC Server & Main | `[MODIFY]` | `internal/adapters/inbound/grpc/crypto_grpc_server.go`, `cmd/server/main.go` | Inject `ports.DocumentStoragePort` vào `CryptoGrpcServer`, triển khai `DeleteSignedDocuments` (worker pool giới hạn 8 goroutines, trả tách bạch `DeletedPaths` & `FailedPaths`) |
| Tests (`Go`) | `[MODIFY]` | `tests/unit/grpc_server_test.go`, `tests/unit/signing_service_test.go` | Unit tests cho `DeleteSignedDocuments` (happy path, partial failure, `NoSuchKey` idempotent, storage nil) |

### 3.3. Backend `.NET Management Service` (`src/management`)

| Layer (Project) | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `QuickSign.Domain.Shared` | `[MODIFY]` | `QuickSignDomainErrorCodes.cs` | Bổ sung `STORAGE_CLEANUP_FAILED` (`503`) và `STORAGE_CLEANUP_ALREADY_RUNNING` (`409`) |
| `QuickSign.Domain` | `[NEW]` / `[MODIFY]` | `Documents/StorageSummaryStats.cs`, `Documents/SignedDocument.cs`, `Repositories/ISignedDocumentRepository.cs` | Record `StorageSummaryStats`, `ClearStoragePath()`, thêm `GetStorageSummaryAsync`, `CountCleanupCandidatesAsync`, `GetCleanupCandidatesAsync` (hỗ trợ cursor `afterId` hoặc lấy batch theo `created_at ASC`), `ClearStoragePathsAsync(IReadOnlyCollection<Guid> documentIds)` |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Repositories/EfCoreSignedDocumentRepository.cs` | Triển khai read-only `.AsNoTracking()` (chỉ chọn `DocType == Pdf && StoragePath != null && StoragePath != ""` và `CreatedAt <= cutoffUtc`), dùng `ExecuteUpdateAsync` (1 câu SQL bulk update) |
| `QuickSign.Infrastructure` | `[MODIFY]` | `Cryptography/CryptoEngineGrpcService.cs` | Triển khai `DeleteSignedDocumentsAsync(IReadOnlyCollection<string> storagePaths, CancellationToken)` |
| `QuickSign.Application.Contracts` | `[NEW]` / `[MODIFY]` | `DTOs/Admin/AdminStorageDtos.cs`, `Infrastructure/ICryptoEngineGrpcService.cs`, `Services/IAdminAppService.cs`, `Services/IStorageCleanupJobQueue.cs` | DTOs `AdminStorageSummaryDto`, `StorageCleanupRequestDto`, `StorageCleanupCandidateDto`, `StorageCleanupPreviewResponseDto`, `StorageCleanupJobStatusDto`; contract hàng đợi `IStorageCleanupJobQueue` |
| `QuickSign.Application` | `[NEW]` / `[MODIFY]` | `Services/StorageCleanupJobQueue.cs`, `Services/StorageCleanupBackgroundService.cs`, `Services/AdminAppService.cs`, `DependencyInjection.cs` | Hàng đợi bounded `Channel`, `StorageCleanupBackgroundService` chạy từng micro-batch 20 tệp (gọi gRPC xóa S3 $\rightarrow$ `ExecuteInTransactionAsync` + retry 3 lần backoff cập nhật DB $\rightarrow$ cập nhật tiến độ Redis); `AdminAppService` xử lý Summary, Preview, Enqueue (`202`), và GetJobStatus |
| `QuickSign.HttpApi` | `[MODIFY]` | `Controllers/AdminController.cs` | Expose `GET /api/v1/admin/storage/summary`, `POST /api/v1/admin/storage/cleanup/preview`, `POST /api/v1/admin/storage/cleanup` (`202 Accepted`), `GET /api/v1/admin/storage/cleanup/jobs/{jobId}` |
| Tests (`.NET`) | `[MODIFY]` | `QuickSign.Application.Tests/Admin/AdminAppServiceTests.cs` | Bổ sung unit tests cho Summary, Preview Dry-Run, Enqueue `202` + chặn trùng `409`, và Worker Micro-Batch (happy path, S3 partial failure bỏ qua file lỗi, DB retry 3 lần khi commit lỗi, non-admin `403`) |

### 3.4. Frontend `Next.js Web Portal` (`src/web`)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Types & Service | `[MODIFY]` | `src/features/admin/types/admin.types.ts`, `src/services/admin.service.ts` | Thêm types & API client `getStorageSummary()`, `previewStorageCleanup(input)`, `enqueueStorageCleanup(input)`, `getStorageCleanupJob(jobId)` |
| Admin UI & Nav | `[NEW]` / `[MODIFY]` | `src/app/(admin)/admin/storage/page.tsx`, `src/features/admin/components/admin-storage-manager.tsx`, `src/components/layout/portal-shell.tsx` | Trang `/admin/storage`: 3 KPI thẻ lưu trữ, bộ lọc `olderThanDays` (preset 30/90/180/365 + nhập tay) & `search`, nút **Xem trước**, bảng mẫu, Modal xác nhận kích hoạt job chạy nền tức thì, **Thanh tiến độ real-time** (poll `1.5s`, hiện `deleted / failed / dbSyncPending`), và tự khôi phục tiến độ nếu F5; thêm mục **Lưu trữ S3** vào `PortalShell` |
| User Documents UI | `[MODIFY]` | `src/features/documents/components/documents-list.tsx` | Với tài liệu `PDF` có `!doc.storagePath`: hiển thị nhãn *"Đã dọn tệp lưu trữ"* thay vì nút Tải về lỗi 404 |
| i18n & Tests | `[MODIFY]` | `src/locales/{vi,en}/admin.json`, `src/locales/{vi,en}/dashboard.json`, `src/locales/{vi,en}/errors.json`, `tests/admin-service.test.ts` | Dịch 100% nhãn tự nhiên VI/EN, 2 mã lỗi mới, và Vitest tests cho `adminService` storage endpoints |

### 3.5. Tài Liệu (`docs/`)
* `[MODIFY]` `docs/quicksign_api_specification.md`: Đặc tả 4 endpoint `/api/v1/admin/storage/*` (bao gồm HTTP `202 Accepted`).
* `[MODIFY]` `docs/error_codes.md`: Đăng ký `STORAGE_CLEANUP_FAILED` và `STORAGE_CLEANUP_ALREADY_RUNNING`.

---

## 4. Error Codes Impact

| Error Code | HTTP Status | Origin Service | Technical Description | Vietnamese UI Message (`vi`) | English UI Message (`en`) |
| :--- | :---: | :---: | :--- | :--- | :--- |
| `STORAGE_CLEANUP_FAILED` | `503` | `.NET` / `Go` | S3 storage adapter unavailable or cleanup pipeline failed | Không thể thực hiện dọn tệp lưu trữ trên S3 lúc này. Vui lòng thử lại sau. | Unable to clean up stored PDF files from S3 right now. Please try again later. |
| `STORAGE_CLEANUP_ALREADY_RUNNING` | `409` | `.NET` | Another storage cleanup background job is already queued or running | Hiện đang có một tiến trình dọn dẹp lưu trữ chạy nền. Vui lòng chờ hoàn tất. | A storage cleanup background job is already running. Please wait for it to finish. |

---

## 5. Performance & Background Offloading
* **100% Background Offloading (`AGENT.md` §5.4):** `POST /api/v1/admin/storage/cleanup` trả về `202 Accepted` ngay lập tức (`< 50ms`), toàn bộ tác vụ xóa S3 + cập nhật DB chạy trong `StorageCleanupBackgroundService` với `IServiceScopeFactory` (không giữ DbContext lâu, không block HTTP thread).
* **Micro-Batch 20 tệp + Bulk SQL `ExecuteUpdateAsync`:** Mỗi micro-batch gọi 1 lần gRPC (Go xóa song song tối đa 8 workers trên Garage S3) và 1 lần `UPDATE signed_documents SET storage_path = NULL WHERE id = ANY(...)` trong 1 transaction PostgreSQL, kèm retry 3 lần backoff nếu DB gặp lỗi tạm thời.
* **Không tạo bảng DB mới:** Trạng thái tiến độ job lưu trên Redis (`ICacheService`, TTL 24 giờ) có fallback in-memory, đủ nhẹ và bền vững qua F5.

---

## 6. Execution Checklist

- [x] **Bước 0:** Chuyển trạng thái file plan từ `DRAFT` $\rightarrow$ `APPROVED` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Protobuf & `Go` Crypto Engine):** Cập nhật `crypto_engine.proto`, sinh lại `pb/crypto_engine*.pb.go`, triển khai `S3StorageAdapter.DeleteSignedDocument`, `CryptoGrpcServer.DeleteSignedDocuments`, wiring tại `cmd/server/main.go`; chạy `go vet ./...` & `go test -v ./internal/... ./tests/unit/...`.
- [x] **Bước 2 (`.NET` Domain, EF Core & Infrastructure):** Bổ sung `STORAGE_CLEANUP_FAILED` & `STORAGE_CLEANUP_ALREADY_RUNNING`, `StorageSummaryStats`, `SignedDocument.ClearStoragePath()`, mở rộng `ISignedDocumentRepository` / `EfCoreSignedDocumentRepository`, và triển khai `CryptoEngineGrpcService.DeleteSignedDocumentsAsync`.
- [x] **Bước 3 (`.NET` Background Worker, Application, HttpApi & Tests):** Tạo `AdminStorageDtos`, `IStorageCleanupJobQueue` / `StorageCleanupJobQueue`, `StorageCleanupBackgroundService` (micro-batch 20 + transaction + retry 3 lần), cập nhật `IAdminAppService`, `AdminAppService`, `AdminController` (`202 Accepted` + job polling), và bổ sung unit tests; chạy `dotnet build -c Release -m:1` & `dotnet test -c Release -m:1 --no-build`.
- [x] **Bước 4 (`Next.js` Web Portal):** Cập nhật `admin.types.ts`, `admin.service.ts`, tạo `/admin/storage` & `AdminStorageManager` (có thanh tiến độ real-time), cập nhật `PortalShell`, `documents-list.tsx`, i18n `vi`/`en`, và `tests/admin-service.test.ts`; chạy `npm run typecheck`, `npm run test`, `npm run build`.
- [x] **Bước 5 (Docs & Handover):** Cập nhật `docs/quicksign_api_specification.md`, `docs/error_codes.md`, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/` và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | Admin gọi `POST /api/v1/admin/storage/cleanup` | `.NET` | Trả về ngay **`202 Accepted`** kèm `jobId` & `status = "QUEUED"`; background worker tự động chạy từng micro-batch 20 tệp |
| **Happy Path** | Worker xử lý micro-batch: S3 xóa thành công 20/20 tệp | `.NET` & `Go` | Cập nhật `storage_path = NULL` trong 1 PostgreSQL transaction; trạng thái job chuyển `COMPLETED`, giữ nguyên metadata/hash để `/verify` vẫn **`VALID`** |
| **Edge / Boundary** | S3 partial failure: 15/20 tệp xóa được, 5 tệp lỗi S3 | `.NET` & `Go` | Chỉ 15 bản ghi xóa S3 thành công được cập nhật `storage_path = NULL`; 5 bản ghi lỗi bị bỏ qua giữ nguyên `storage_path`; job báo `COMPLETED_WITH_WARNINGS` |
| **Edge / Boundary** | S3 xóa thành công nhưng DB commit lỗi tạm thời lần 1, thành công lần 2 | `.NET` | Cơ chế retry 3 lần (backoff) tự commit thành công mà không mất đồng bộ |
| **Edge / Boundary** | S3 xóa thành công nhưng DB lỗi cả 3 lần retry | `.NET` & `Go` | Transaction rollback giữ `storage_path`, tăng `dbSyncPendingCount`, job báo `COMPLETED_WITH_WARNINGS`; lần chạy sau Go coi `NoSuchKey` là thành công idempotent để DB tự chữa lành `storage_path = NULL` |
| **Security / Failure** | Admin bấm dọn lần 2 khi job trước đang chạy | `.NET` | Trả `409 STORAGE_CLEANUP_ALREADY_RUNNING` kèm `activeJobId` |
| **Security / Failure** | User thường gọi `/api/v1/admin/storage/*` hoặc `olderThanDays = 0` | `.NET` | Trả `403 FORBIDDEN_ACCESS` hoặc `400 INVALID_PAYLOAD` |
