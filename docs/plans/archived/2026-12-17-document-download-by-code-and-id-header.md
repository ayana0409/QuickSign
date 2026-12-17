# Enterprise Plan: Bổ Sung `X-Document-Id`, Tải Tài Liệu Theo `documentCode` & Hardening Bảo Mật

## 1. Metadata
- **Status**: `COMPLETED`
- **Created Date**: `2026-12-17`
- **Related Request**: QuickBite Integration Change Request (`quicksign-api-change-request.md`)
- **Affected Layers**: `src/crypto-engine`, `docs/`

---

## 2. Architecture Impact

Không cần chỉnh sửa `src/management` (.NET), `src/web` (Next.js), hoặc DB Migration (tầng repository `DocumentRepositoryPort` / `PgxDocumentRepository` đã có sẵn `GetSignedDocumentByCode`).

### Files to Modify
1. `src/crypto-engine/internal/core/domain/signing.go`
   - Thêm `DocumentID string` vào `SignPdfOutput` và `SignJsonOutput`.
2. `src/crypto-engine/internal/core/services/signing_service.go`
   - Gán `DocumentID: docEntity.ID` trong `SignPdf` và `SignJson`.
3. `src/crypto-engine/internal/adapters/inbound/http/sign_handler.go`
   - `HandleSignPdf`: bổ sung response header `X-Document-Id` và cập nhật Swagger annotation.
   - `HandleSignJson`: bổ sung `DocumentID string` (`json:"documentId"`) vào `signJsonResponse`, bổ sung response header `X-Document-Id`, cập nhật Swagger annotation.
4. `src/crypto-engine/internal/adapters/inbound/http/document_handler.go`
   - Tách logic phục vụ tải tài liệu dùng chung vào helper `serveSignedDocument(w, r, userId, doc)`.
   - `HandleDownloadDocument`: validate `id` bằng `uuid.Parse` (`400 INVALID_PAYLOAD`), gọi `GetSignedDocumentByID` -> `serveSignedDocument`.
   - Thêm `HandleDownloadDocumentByCode`: chuẩn hóa `strings.TrimSpace` + `strings.ToUpper`, validate format `^DOC-\d{4}-[A-F0-9]{8}$` (`400 INVALID_PAYLOAD`), gọi `GetSignedDocumentByCode` -> `serveSignedDocument`.
   - Trong `serveSignedDocument`: kiểm tra quyền sở hữu `doc.UserID != userId` (`403 FORBIDDEN_ACCESS`); xử lý cửa sổ 60s cho PDF chưa hoàn tất Async S3 Upload (`503 SERVICE_UNAVAILABLE` + `Retry-After: 2` + `details`); set headers `X-Document-Id`, `X-Document-Code`, `Cache-Control: private, no-store`, `X-Content-Type-Options: nosniff`.
   - Bổ sung Swaggo godoc comments bằng tiếng Anh.
5. `src/crypto-engine/internal/adapters/inbound/http/router.go`
   - `GET /api/v1/documents/{id}/download`: đổi rate-limit bucket key thành `"download"` và siết `RequireAuth("sign", ...)`.
   - Thêm `GET /api/v1/documents/code/{documentCode}/download`: rate-limit bucket key `"download"` và `RequireAuth("sign", cfg.DocumentHandler.HandleDownloadDocumentByCode)`.
   - `corsMiddleware`: cập nhật `Access-Control-Expose-Headers` thành `Content-Disposition, X-Document-Code, X-Document-Id`.
6. `docs/quicksign_api_specification.md`
   - Cập nhật mục 8.1 (`POST /api/v1/sign/pdf`), mục 8.2 (`POST /api/v1/sign/json`), mục 8.5 (`GET /api/v1/documents/{id}/download`) và bổ sung mục 8.6 (`GET /api/v1/documents/code/{documentCode}/download`) kèm lưu ý Async S3 Upload & `Retry-After`.
7. `src/crypto-engine/tests/unit/document_handler_test.go` (và các unit test liên quan)
   - Cập nhật fixture `docId` sang UUID hợp lệ và bổ sung test cases mới.

---

## 3. Error Codes Impact

Không phát sinh mã lỗi mới. Tái sử dụng các mã lỗi `SCREAMING_SNAKE_CASE` đã có trong `docs/error_codes.md`:
- `INVALID_PAYLOAD` (`400`)
- `UNAUTHORIZED` (`401`)
- `FORBIDDEN_ACCESS` (`403`)
- `API_KEY_SCOPE_INSUFFICIENT` (`403`)
- `DOCUMENT_NOT_FOUND` (`404`)
- `SERVICE_UNAVAILABLE` (`503`)

---

## 4. Performance & Background Offloading

- Giữ nguyên cơ chế Async S3 Upload qua bounded worker pool (`enqueueUploadTask`) trong `SigningService.SignPdf` để không làm tăng độ trễ response ký số.
- Tách rate-limit bucket `"download"` khỏi `"sign"` giúp lưu lượng tải lại hóa đơn không chiếm quota ký số thời gian thực.
- Validate UUID và format `documentCode` ngay tại HTTP handler giúp loại bỏ sớm các request sai định dạng trước khi chạm PostgreSQL.

---

## 5. Execution Checklist

- [x] Cập nhật `SignPdfOutput` và `SignJsonOutput` trong `src/crypto-engine/internal/core/domain/signing.go`.
- [x] Gán `DocumentID: docEntity.ID` trong `SigningService.SignPdf` và `SigningService.SignJson`.
- [x] Cập nhật `HandleSignPdf` và `HandleSignJson` trong `sign_handler.go` để trả header `X-Document-Id` (và `documentId` trong JSON body).
- [x] Refactor `document_handler.go` (`serveSignedDocument`), thêm validate UUID/`documentCode`, thêm `HandleDownloadDocumentByCode`, thêm security headers và xử lý 60s Async S3 Upload (`503` + `Retry-After: 2`).
- [x] Cập nhật `router.go` (thêm route `/code/{documentCode}/download`, scope `"sign"`, bucket `"download"`, CORS expose `X-Document-Id`).
- [x] Cập nhật `docs/quicksign_api_specification.md`.
- [x] Cập nhật & bổ sung unit tests trong `src/crypto-engine/tests/unit/`.
- [x] Chạy `go vet ./...` và `go test -v -race ./...` trong `src/crypto-engine`.

---

## 6. Test Verification Matrix

| Nhóm kiểm thử | Kịch bản | Kết quả kỳ vọng |
| :--- | :--- | :--- |
| **Happy Path** | `POST /api/v1/sign/pdf` | `200 OK`, có header `X-Document-Id` là UUID hợp lệ và `X-Document-Code`. |
| **Happy Path** | `POST /api/v1/sign/json` | `200 OK`, có header `X-Document-Id` và `documentId` trong JSON body. |
| **Happy Path** | `GET /api/v1/documents/{id}/download` & `/code/{documentCode}/download` (cả lowercase/uppercase) | `200 OK` cho PDF và JWS, trả đủ `X-Document-Id` & `X-Document-Code`. |
| **Happy Path** | CORS preflight / response headers | `Access-Control-Expose-Headers` chứa `Content-Disposition, X-Document-Code, X-Document-Id`. |
| **Edge / Boundary** | `{id}` không phải UUID | `400 INVALID_PAYLOAD` trước khi query DB. |
| **Edge / Boundary** | `{documentCode}` sai format / ký tự đặc biệt | `400 INVALID_PAYLOAD` trước khi query DB. |
| **Edge / Boundary** | PDF mới tạo `<= 60s`, `storage_path` rỗng, `storagePort != nil` | `503 SERVICE_UNAVAILABLE`, header `Retry-After: 2`. |
| **Edge / Boundary** | PDF tạo `> 60s`, `storage_path` rỗng | `404 DOCUMENT_NOT_FOUND`. |
| **Security** | `X-API-Key` chỉ có scope `verify` gọi endpoint download | `403 API_KEY_SCOPE_INSUFFICIENT`. |
| **Security** | `X-API-Key` có scope `sign` hoặc `Bearer JWT` của chủ sở hữu | `200 OK`. |
| **Security** | Truy cập tài liệu của user khác | `403 FORBIDDEN_ACCESS`. |
| **Security** | Headers chống cache & sniffing khi download | Có `Cache-Control: private, no-store` và `X-Content-Type-Options: nosniff`. |
| **Isolation** | Rate-limit bucket `"download"` vs `"sign"` | Exhaust `"download"` không chặn `"sign"`. |

### Verification Commands
- `go vet ./...`
- `go test -v -race ./...`
