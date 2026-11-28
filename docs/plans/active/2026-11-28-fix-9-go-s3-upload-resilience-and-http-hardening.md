# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-9: TĂNG ĐỘ BỀN VỮNG S3 UPLOAD, SANITIZE HEADER DOWNLOAD, CHỐNG SPOOF IP & CHẶN GIỚI HẠN UPLOAD (GO CRYPTO ENGINE)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-9-GO-S3-AND-HTTP-HARDENING`
* **File Kế Hoạch:** `docs/plans/active/2026-11-28-fix-9-go-s3-upload-resilience-and-http-hardening.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa chỉnh sửa mã nguồn)*
* **Mức Độ Ưu Tiên:** `HIGH` (Ngăn mất dữ liệu S3, chống giả mạo rate-limit, chống OOM DoS và chuẩn hóa tải file tiếng Việt)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `internal/core/services/signing_service.go`, `internal/adapters/inbound/http/sign_handler.go`, `document_handler.go`, `verify_handler.go`, `http_helpers.go` (mới), `internal/config/config.go`, `cmd/server/main.go`, `.env.example`, và unit tests.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Mất file PDF trên S3 âm thầm khi tải cao hoặc lỗi mạng (`signing_service.go`):**
   * Queue buffer 64 với `select { case ... default: }` bỏ qua luôn khi đầy; worker chỉ thử 1 lần rồi log `[WARN]` khi S3 hoặc `UpdateDocumentStoragePath` gặp lỗi tạm thời (gây mất khả năng tải lại và sinh orphan S3 object).
   * **Giải pháp:**
     - Thêm retry có exponential backoff (3 lần, ví dụ `500ms`, `1.5s`, `3s`) độc lập cho bước `SaveSignedDocument` (S3) và bước `UpdateDocumentStoragePath` (PostgreSQL).
     - Nếu `SaveSignedDocument` thành công nhưng `UpdateDocumentStoragePath` thất bại sau toàn bộ các lần retry, thực hiện bù trừ best-effort `DeleteSignedDocument` trên S3 để tránh orphan object và log `[ERROR]` đầy đủ (`docId`, `docCode`, `objectKey`).
     - Khi đẩy vào `uploadQueue`, chờ có timeout ngắn (ví dụ 2 giây bằng `time.NewTimer`) thay vì drop tức thì ở nhánh `default:`, đồng thời tăng số worker mặc định lên 4 và ghi log `[ERROR]` rõ ràng nếu vẫn quá tải.
2. **Chưa sanitize `Content-Disposition` & lỗi tên file tiếng Việt (`sign_handler.go`, `document_handler.go`):**
   * Chèn thẳng tên file vào `attachment; filename="%s"` không lọc `"`, `\`, `/`, ký tự điều khiển; không phân biệt hoa/thường `.PDF`; thiếu `filename*=UTF-8''...`.
   * **Giải pháp:**
     - Tạo helper `buildAttachmentContentDisposition(originalName, fallbackCode, suffix string) string`: lấy `filepath.Base`, cắt `.pdf`/`.PDF` không phân biệt hoa thường, lọc bỏ ký tự điều khiển (`< 0x20`, `0x7f`) và ký tự nguy hiểm (`"`, `\`, `;`), tạo đồng thời ASCII fallback `filename="..."` và `filename*=UTF-8''<url-escaped>` theo RFC 6266/8187.
3. **Giả mạo IP rate-limit qua `X-Forwarded-For` / `X-Real-IP` (`verify_handler.go`):**
   * `extractClientIP` tin tưởng tuyệt đối `parts[0]` của `X-Forwarded-For` và `X-Real-IP`, dễ bị spoof để vượt rate-limit 10 phút và thổi phồng `unique_verify_count`.
   * **Giải pháp:**
     - Thêm cấu hình `TRUSTED_PROXY_CIDRS` trong `config.go` (**mặc định rỗng = Fail-Closed**: không tin bất kỳ `X-Forwarded-For` / `X-Real-IP` nào nếu chưa khai báo tường minh CIDR của Reverse Proxy tin cậy).
     - Viết `ClientIPExtractor` dùng `net.SplitHostPort` + `netip.ParseAddr`: nếu `TrustedProxies` rỗng hoặc peer IP (`r.RemoteAddr`) **không** thuộc `TrustedProxies`, bỏ qua hoàn toàn `X-Forwarded-For` & `X-Real-IP` và trả về peer IP. Nếu thuộc `TrustedProxies`, duyệt `X-Forwarded-For` **từ phải sang trái** và chọn IP hợp lệ đầu tiên không thuộc `TrustedProxies` (fallback `X-Real-IP` chỉ khi là IP hợp lệ).
4. **Chặn cứng kích thước upload (OOM DoS protection — thống nhất 25 MB toàn hệ thống):**
   * Bọc `r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)` (25 MB + overhead multipart 1 MB) tại `HandleSignPdf` và `HandleVerifyFile` trước khi gọi `ParseMultipartForm` / `io.ReadAll`, trả về `413` / `400 INVALID_PAYLOAD` chuẩn `SCREAMING_SNAKE_CASE` khi vượt giới hạn.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Go Config | `[MODIFY]` | `src/crypto-engine/internal/config/config.go`, `.env.example` | Thêm `TrustedProxyCIDRs` (`TRUSTED_PROXY_CIDRS`) |
| Signing Service | `[MODIFY]` | `src/crypto-engine/internal/core/services/signing_service.go` | Retry exponential backoff cho S3 upload & DB `UpdateDocumentStoragePath`, compensating delete S3 nếu DB fail hết retry, enqueue có bounded wait timeout |
| HTTP Helpers | `[NEW]` | `src/crypto-engine/internal/adapters/inbound/http/http_helpers.go` | Helper `buildAttachmentContentDisposition` (RFC 6266/8187), `ClientIPExtractor` (trusted proxy CIDRs), và hằng số `MaxPdfUploadBytes = 25 << 20` |
| HTTP Handlers | `[MODIFY]` | `sign_handler.go`, `document_handler.go`, `verify_handler.go`, `cmd/server/main.go` | Áp dụng `buildAttachmentContentDisposition`, `ClientIPExtractor`, và `http.MaxBytesReader` |
| Unit Tests | `[NEW]` / `[MODIFY]` | `tests/unit/http_helpers_test.go`, `signing_service_test.go`, `document_handler_test.go` | Test retry S3, compensating S3 delete, sanitize tên file tiếng Việt & ký tự độc hại, chống spoof `X-Forwarded-For`, và chặn upload vượt 25 MB |

---

## 4. Error Codes Impact
* Tái sử dụng mã lỗi hiện có trong `docs/error_codes.md`: `INVALID_PAYLOAD` (HTTP `400` hoặc `413` khi vượt giới hạn dung lượng upload). Không cần thêm mã lỗi mới.

---

## 5. Performance & Background Offloading
* S3 upload vẫn chạy bất đồng bộ trên worker pool (tăng lên 4 workers) để không chặn phản hồi HTTP `/api/v1/sign/pdf`.
* `http.MaxBytesReader` cắt luồng ngay ở tầng đọc socket, tránh ghi file tạm hàng trăm MB lên đĩa hoặc tiêu thụ RAM quá mức.

---

## 6. Execution Checklist
- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (S3 Upload Resilience):** Cập nhật `signing_service.go` thêm retry backoff, compensating S3 cleanup khi DB lỗi, và tăng worker lên 4 trong `main.go`.
- [ ] **Bước 2 (HTTP Hardening):** Tạo `http_helpers.go` với `buildAttachmentContentDisposition` và `ClientIPExtractor`; cập nhật `config.go`, `sign_handler.go`, `document_handler.go`, `verify_handler.go`, `main.go` (kèm `http.MaxBytesReader`).
- [ ] **Bước 3 (Testing):** Viết unit tests đầy đủ; chạy `go vet ./...` và `go test -v -race ./...`.
- [ ] **Bước 4 (Handover):** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Upload PDF tên `Hợp đồng_2026.PDF` ($\le 25\text{MB}$) và tải lại từ `/documents/{id}/download` | Header `Content-Disposition` có cả `filename="..."` an toàn và `filename*=UTF-8''...` giữ đúng dấu tiếng Việt |
| **Edge / Boundary** | S3 trả lỗi 2 lần đầu, thành công ở lần thứ 3 | Worker tự retry thành công và cập nhật `storage_path` trong DB |
| **Edge / Boundary** | S3 upload thành công nhưng `UpdateDocumentStoragePath` lỗi cả 3 lần | Worker gọi `DeleteSignedDocument` bù trừ để không để lại orphan object |
| **Security / Failure** | Tên file chứa `"; filename="evil.exe` hoặc `../../secret\r\n.pdf` | Ký tự nguy hiểm và path traversal bị loại bỏ hoàn toàn khỏi header |
| **Security / Failure** | Client trực tiếp (không phải Trusted Proxy) gửi `X-Forwarded-For: 1.2.3.4` | Bị bỏ qua, trả về đúng IP peer thật từ `r.RemoteAddr` |
| **Security / Failure** | Client sau Trusted Proxy gửi `X-Forwarded-For: 9.9.9.9, 203.0.113.5` | Duyệt từ phải sang trái lấy đúng `203.0.113.5`, không lấy `9.9.9.9` |
| **Security / Failure** | Upload payload vượt quá 25 MB tới `/sign/pdf` hoặc `/verify/file` | Bị cắt bởi `http.MaxBytesReader`, trả lỗi chuẩn JSON không gây OOM |
