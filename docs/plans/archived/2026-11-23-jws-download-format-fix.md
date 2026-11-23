# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## CHUẨN HÓA ĐỊNH DẠNG TẢI TÀI LIỆU KÝ JWS (`.jws` / `application/jose`)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-23-JWS-DOWNLOAD-FORMAT`
* **File Kế Hoạch:** `docs/plans/active/2026-11-23-jws-download-format-fix.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành & nghiệm thu)*
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — Đổi tên file tải về cho tài liệu JWS từ `<documentCode>_signed.json` sang `<documentCode>.jws` và `Content-Type` từ `application/json` sang `application/jose; charset=utf-8` (RFC 7515 §9.2); cập nhật unit test `document_handler_test.go`.
  - `src/web/` — Đổi fallback filename trong `documents-list.tsx` sang `<documentCode>.jws`, bổ sung `application/jose` vào thuộc tính `accept` của `jws-input-panel.tsx` tại `/verify`.
  - `docs/` — Cập nhật mục 8.5 của `docs/quicksign_api_specification.md`.
* **Không tác động tới:** `src/management/`, PostgreSQL Schema Migrations, S3 Storage.

---

## 2. Mục Tiêu & Bối Cảnh

Khi ký dữ liệu JSON tại `/sign`, kết quả trả ra là chuỗi **JWS Compact Serialization** (`header.payload.signature` theo RFC 7515), **không phải** một đối tượng JSON hợp lệ. Việc tải file về với đuôi `.json` và `Content-Type: application/json` khiến các trình xem JSON báo lỗi cú pháp.

Kế hoạch này chuẩn hóa định dạng tải về sang tệp **`.jws`** (`Content-Type: application/jose; charset=utf-8`), tương thích trực tiếp với nút nạp tệp `.jws` trên trang `/verify`.

---

## 3. Architecture Impact (Thành Phần Thay Đổi)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Go HTTP Handler | `[MODIFY]` | `src/crypto-engine/internal/adapters/inbound/http/document_handler.go` | Đổi `fileName` sang `<documentCode>.jws` và `Content-Type` sang `application/jose; charset=utf-8` |
| Go Unit Test | `[MODIFY]` | `src/crypto-engine/tests/unit/document_handler_test.go` | Cập nhật assertion `Content-Type: application/jose` và `filename="<docCode>.jws"` |
| Web Documents | `[MODIFY]` | `src/web/src/features/documents/components/documents-list.tsx` | Đổi fallback filename cho `docType === 2` từ `_signed.json` sang `.jws` |
| Web Verify | `[MODIFY]` | `src/web/src/features/verification/components/jws-input-panel.tsx` | Bổ sung `application/jose` vào danh sách `accept` của input chọn file |
| API Docs | `[MODIFY]` | `docs/quicksign_api_specification.md` | Cập nhật mục 8.5 phản ánh định dạng `.jws` và `application/jose` |

---

## 4. Error Codes Impact
* **Không thêm hoặc thay đổi mã lỗi.**

---

## 5. Performance & Background Offloading
* Không phát sinh tác vụ nền hay truy vấn SQL mới.

---

## 6. Execution Checklist

- [x] **Bước 0:** Cập nhật trạng thái file plan sang `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (`Go`):** Cập nhật `document_handler.go` và `document_handler_test.go`; chạy `go vet ./...` và `go test -v ./tests/unit/...`.
- [x] **Bước 2 (`Next.js`):** Cập nhật `documents-list.tsx` và `jws-input-panel.tsx`; chạy `npm run typecheck`, `npm run test`, `npm run build`.
- [x] **Bước 3 (`Docs` & Handover):** Cập nhật `docs/quicksign_api_specification.md`, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/`, và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | Gọi `GET /api/v1/documents/{id}/download` với tài liệu JWS | `Go` | Trả `200 OK`, `Content-Type: application/jose; charset=utf-8`, `filename="<docCode>.jws"`, body là chuỗi JWS compact nguyên vẹn |
| **Happy Path** | Bấm **Tải về** tài liệu JWS trên `/documents`, sau đó nạp lại tệp `.jws` vào `/verify` | `Web` | Tải tệp `<docCode>.jws` thành công và `/verify` đọc & xác thực hợp lệ (`VALID`) |
| **Edge / Boundary** | Header `Content-Disposition` bị ẩn/thiếu trên client | `Web` | Fallback tên tệp về `<docCode>.jws` thay vì `.json` |
| **Security / Failure** | User khác gọi `/download` tài liệu JWS | `Go` | Vẫn trả `403 FORBIDDEN_ACCESS` |
