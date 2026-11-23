# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## TÍCH HỢP LƯU TRỮ S3 (GARAGE S3-COMPATIBLE) & TẢI TÀI LIỆU ĐÃ KÝ TẠI `/documents`

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-23-S3-STORAGE-DOWNLOAD`
* **File Kế Hoạch:** `docs/plans/active/2026-11-23-s3-storage-and-document-download.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành & nghiệm thu; dùng sẵn bucket `app-assets`, không gọi `MakeBucket`)*
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — Thêm `DocumentStoragePort` (`ports/outbound.go`), Adapter `s3_storage` dùng `minio-go/v7` tương thích ngược **Garage S3** (Path-Style + AWS SigV4), cấu hình biến môi trường `S3_*`, tích hợp upload PDF đã ký lên S3 khi ký và endpoint `GET /api/v1/documents/{id}/download`, bổ sung unit tests.
  - `src/web/` — Bổ sung `getAuthenticatedBlob` vào `goCryptoHttpClient.ts`, `downloadSignedDocument` vào `crypto.service.ts`, nút **Tải về** trên `/documents` (`documents-list.tsx`), nhãn i18n `vi`/`en`, và unit test Vitest.
  - `docs/` — Cập nhật `docs/quicksign_api_specification.md` bổ sung đặc tả `GET /api/v1/documents/{id}/download`.
* **Không tác động tới:** `src/management/`, PostgreSQL Schema Migrations (cột `storage_path` trong `signed_documents` đã tồn tại sẵn).

---

## 2. Mục Tiêu & Bối Cảnh

Hiện tại khi ký PDF tại `/sign`, Go Crypto Engine chỉ xử lý trong RAM và trả trực tiếp mảng byte về cho trình duyệt tải ngay, còn bảng `signed_documents` chỉ lưu metadata & mã băm SHA-256 (`storage_path = NULL`). Do đó khi người dùng quay lại `/documents`, hệ thống không có bản nhị phân PDF để tải lại.

Kế hoạch này giải quyết triệt để vấn đề trên bằng cách:
1. **Lưu trữ tệp PDF đã ký lên S3 (tương thích Garage S3 / MinIO / AWS S3)**:
   * Tuân thủ **Hexagonal Architecture** (`AGENT.md` §1.2): định nghĩa `DocumentStoragePort` ở `internal/core/ports/` và triển khai `S3StorageAdapter` tại `internal/adapters/outbound/s3_storage/`.
   * Cấu hình chuẩn **Path-Style (`BucketLookupPath`)** và **Region linh hoạt** (`garage`, `us-east-1`, v.v.) qua biến môi trường `S3_*` trong `.env` (tuyệt đối không hardcode thông tin nhạy cảm).
2. **Cung cấp API tải tài liệu đã ký (`GET /api/v1/documents/{id}/download`)**:
   * Bảo vệ bằng `AuthMiddleware.RequireAuth` (JWT Bearer / API Key) và kiểm tra quyền sở hữu (`doc.UserID == userId`).
   * Với **PDF**: đọc stream từ S3 theo `storage_path` và trả về tệp `<tên>_signed.pdf`.
   * Với **JSON (JWS)**: đọc trực tiếp từ `signature_value` trong PostgreSQL và trả về `<documentCode>_signed.json`.
3. **Nút Tải về trên `/documents` (`src/web`)**:
   * Hiển thị nút **Tải về** bên cạnh nút **Lịch sử kiểm tra** cho các tài liệu JSON và các tài liệu PDF có `storagePath`.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

### 3.1. Luồng Ký & Lưu Trữ S3 + Tải Lại Tài Liệu

```mermaid
sequenceDiagram
    autonumber
    actor User as Người dùng
    participant Web as Next.js (/sign & /documents)
    participant Go as Go Crypto Engine (:50052)
    participant S3 as Garage S3 / S3-Compatible
    participant PG as PostgreSQL (signed_documents)

    rect rgb(235, 248, 255)
        Note over User,PG: 1. Luồng Ký PDF & Lưu S3
        User->>Web: Tải lên PDF tại /sign
        Web->>Go: POST /api/v1/sign/pdf
        Go->>Go: Ký số PAdES-BES + QR Code trong RAM
        Go-->>Web: 200 OK (Trả PDF đã ký ngay cho người dùng)
        Note right of Go: Worker nền bất đồng bộ (hoặc upload trước save)
        Go->>S3: PutObject("signed/{userId}/{docCode}.pdf")
        S3-->>Go: 200 OK (ETag)
        Go->>PG: Cập nhật storage_path = "signed/{userId}/{docCode}.pdf"
    end

    rect rgb(240, 255, 244)
        Note over User,PG: 2. Luồng Tải Lại Tại /documents
        User->>Web: Bấm nút "Tải về" trên /documents
        Web->>Go: GET /api/v1/documents/{id}/download (Bearer JWT)
        Go->>PG: GetSignedDocumentByID(id) & kiểm tra UserID
        Go->>S3: GetObject(doc.StoragePath)
        S3-->>Go: PDF Binary Stream
        Go-->>Web: 200 OK (application/pdf) -> Trình duyệt tải tệp về
    end
```

### 3.2. Go Crypto Engine (`src/crypto-engine`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Dependency | `[MODIFY]` | `go.mod`, `go.sum` | Thêm `github.com/minio/minio-go/v7` (client S3 nhẹ, hỗ trợ Path-Style cho Garage S3) |
| Config | `[MODIFY]` | `internal/config/config.go`, `.env.example` | Thêm cấu hình `S3Endpoint`, `S3Region`, `S3Bucket`, `S3AccessKey`, `S3SecretKey`, `S3UseSSL`, `S3PathStyle` |
| Outbound Port | `[MODIFY]` | `internal/core/ports/outbound.go` | Thêm `DocumentStoragePort` (`SaveSignedDocument`, `ReadSignedDocument`) và thêm `GetSignedDocumentByID`, `UpdateDocumentStoragePath` vào `DocumentRepositoryPort` |
| S3 Adapter | `[NEW]` | `internal/adapters/outbound/s3_storage/s3_adapter.go` | Triển khai `DocumentStoragePort` bằng `minio-go/v7` (tự động xử lý URL có/không có `http://`/`https://`, ép Path-Style cho Garage S3, `EnsureBucket` nếu cần) |
| Repository | `[MODIFY]` | `internal/adapters/outbound/postgres/pgx_repository.go` | Triển khai `GetSignedDocumentByID` và `UpdateDocumentStoragePath` |
| Signing Service | `[MODIFY]` | `internal/core/services/signing_service.go` | Nạp `DocumentStoragePort`, đẩy tác vụ upload S3 + cập nhật `storage_path` qua **Bounded Worker Pool (Channel)** theo `AGENT.md` §5.1 để không làm chậm HTTP response khi ký |
| HTTP Handler & Router | `[NEW]` / `[MODIFY]` | `internal/adapters/inbound/http/document_handler.go`, `router.go`, `cmd/server/main.go` | Thêm `GET /api/v1/documents/{id}/download`, kiểm tra quyền sở hữu (`403` nếu không phải chủ tài liệu), trả PDF từ S3 hoặc JSON từ `signature_value`; shutdown worker pool an toàn khi thoát |
| Unit & Integration Tests | `[MODIFY]` | `tests/unit/signing_service_test.go`, `tests/integration/http_signing_verification_integration_test.go`, `tests/unit/document_handler_test.go` | Bổ sung mock `DocumentStoragePort`, kiểm thử worker upload S3, kiểm thử tải PDF/JSON, kiểm thử `403` khi tải tài liệu của người khác và `404` khi thiếu file |

### 3.3. Frontend `Next.js Web Portal` (`src/web`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| HTTP Client | `[MODIFY]` | `src/services/http/goCryptoHttpClient.ts` | Mở rộng `requestAuthenticated` hỗ trợ `GET`, thêm `getAuthenticatedBlob(path, fallbackFileName, options)` |
| Crypto Service | `[MODIFY]` | `src/services/crypto.service.ts` | Thêm `downloadSignedDocument(documentId, fallbackFileName, signal)` |
| i18n (`vi`/`en`) | `[MODIFY]` | `src/locales/vi/dashboard.json`, `src/locales/en/dashboard.json` | Thêm `documents.download` (`"Tải về"` / `"Download"`) và `documents.downloading` (`"Đang tải..."` / `"Downloading..."`) |
| UI Component | `[MODIFY]` | `src/features/documents/components/documents-list.tsx` | Thêm nút **Tải về** (touch target $\ge 44\text{px}$) trên cả bảng desktop và thẻ mobile cho tài liệu JSON hoặc PDF đã có `storagePath` |
| Unit Tests | `[MODIFY]` | `tests/go-crypto-http-client.test.ts` | Bổ sung test `getAuthenticatedBlob` (đính kèm Bearer, đọc `Content-Disposition`, auto-refresh khi `401`) |

### 3.4. Tài Liệu (`docs/`)
* `[MODIFY]` `docs/quicksign_api_specification.md`: Bổ sung đặc tả endpoint `GET /api/v1/documents/{id}/download`.

---

## 4. Error Codes Impact
* **Không thêm mã lỗi backend mới** — dùng đúng các mã lỗi `SCREAMING_SNAKE_CASE` đã đăng ký trong `docs/error_codes.md`:
  - `UNAUTHORIZED` (`401`): Thiếu hoặc sai JWT / API Key.
  - `FORBIDDEN_ACCESS` (`403`): Người dùng cố tải tài liệu thuộc sở hữu của người khác.
  - `DOCUMENT_NOT_FOUND` (`404`): Không tìm thấy bản ghi tài liệu hoặc tệp PDF chưa có trên S3.
  - `DATABASE_ERROR` (`500`): Lỗi truy vấn PostgreSQL.
  - `SERVICE_UNAVAILABLE` (`503`): Lỗi kết nối tới S3 Storage khi đọc tệp.

---

## 5. Performance & Background Offloading (`AGENT.md` §5.1)
* **Offload S3 Upload bằng Bounded Worker Pool (`SigningService`)**:
  - Sau khi ký PDF và lưu bản ghi `signed_documents` vào PostgreSQL, bản sao `signedBytes` (chỉ khi `storagePort != nil`) được gửi vào buffered channel (`chan storageUploadTask`, dung lượng 64) để worker nền gọi `S3StorageAdapter.SaveSignedDocument(...)` rồi cập nhật `UPDATE signed_documents SET storage_path = $1 WHERE id = $2`.
  - **Lợi ích**: API `POST /api/v1/sign/pdf` trả PDF đã ký cho người dùng **ngay lập tức** mà không phải chờ độ trễ mạng upload lên Garage S3; nếu upload S3 lỗi tạm thời cũng không làm hỏng kết quả ký của người dùng; hỗ trợ graceful shutdown (`Close()` + `sync.WaitGroup`).
* **Stream đọc S3 trực tiếp khi Download**:
  - `ReadSignedDocument` đọc stream từ `minio.Object` và đóng ngay (`defer obj.Close()`) để tránh rò rỉ socket.

---

## 6. Execution Checklist

- [x] **Bước 0:** Sau khi kế hoạch được duyệt, cập nhật trạng thái file plan sang `IN_PROGRESS`.
- [x] **Bước 1 (Go Config & Dependency):** Cài `github.com/minio/minio-go/v7`, cập nhật `config.go` và `.env.example` với các biến `S3_*` (tương thích Garage S3).
- [x] **Bước 2 (Go Ports, S3 Adapter & Postgres):** Thêm `DocumentStoragePort`, triển khai `s3_storage/s3_adapter.go` (Path-Style + SigV4), cập nhật `pgx_repository.go` (`GetSignedDocumentByID`, `UpdateDocumentStoragePath`).
- [x] **Bước 3 (Go Signing Worker & Download Handler):** Tích hợp background worker upload S3 vào `SigningService`, tạo `DocumentHandler` (`GET /api/v1/documents/{id}/download`), đăng ký route trong `router.go` và wire trong `cmd/server/main.go`.
- [x] **Bước 4 (Go Tests):** Cập nhật mocks, viết unit test cho `DocumentHandler` & `SigningService` S3 background upload, chạy `go vet ./...` & `go test -v -race ./...`.
- [x] **Bước 5 (`Next.js` Frontend & Tests):** Cập nhật `goCryptoHttpClient.ts`, `crypto.service.ts`, `locales/{vi,en}/dashboard.json`, `documents-list.tsx`, bổ sung Vitest trong `go-crypto-http-client.test.ts`, chạy `npm run typecheck`, `npm run test`, `npm run build`.
- [x] **Bước 6 (Docs & Handover):** Cập nhật `docs/quicksign_api_specification.md`, kiểm tra sạch dead code & English comments, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/`, và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | Ký PDF khi đã cấu hình S3 | `Go` | Trả file PDF ngay, worker nền đẩy object lên S3 (`signed/{userId}/{docCode}.pdf`) và cập nhật `storage_path` |
| **Happy Path** | Tải tài liệu PDF qua `GET /api/v1/documents/{id}/download` | `Go` | Trả về đúng bytes PDF từ S3 với header `Content-Type: application/pdf` và `Content-Disposition` |
| **Happy Path** | Tải tài liệu JSON qua `GET /api/v1/documents/{id}/download` | `Go` | Trả về chuỗi JWS từ `signature_value` với tên `<docCode>_signed.json` |
| **Happy Path** | Bấm nút **Tải về** trên `/documents` | `Web` | `goCryptoHttpClient.getAuthenticatedBlob` gửi Bearer token, tải Blob và kích hoạt download file |
| **Edge / Boundary** | Không cấu hình `S3_ENDPOINT` (chạy local tối giản) | `Go` | Engine vẫn khởi động & ký PDF bình thường, `storage_path` giữ `NULL` |
| **Edge / Boundary** | PDF cũ chưa có `storage_path` | `Go` & `Web` | UI ẩn nút tải; nếu gọi API trực tiếp trả `404 DOCUMENT_NOT_FOUND` |
| **Security / Failure** | User A gọi `/download` với ID tài liệu của User B | `Go` | Trả về `403 FORBIDDEN_ACCESS` |
| **Security / Failure** | Gọi `/download` không có JWT / JWT hết hạn | `Go` & `Web` | Trả `401 UNAUTHORIZED`; Web tự động Single-Flight Refresh 1 lần |
