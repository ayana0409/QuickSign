# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-8: CHUẨN HÓA KIỂM TRA THU HỒI, SUBMITTED HASH & AUDIT LOG TRONG `VerificationService` (GO CRYPTO ENGINE)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-8-GO-VERIFICATION-INTEGRITY`
* **File Kế Hoạch:** `docs/plans/active/2026-11-28-fix-8-go-verification-integrity-and-audit-logs.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa chỉnh sửa mã nguồn)*
* **Mức Độ Ưu Tiên:** `HIGH` (Tính toàn vẹn mật mã học, kiểm tra thu hồi chứng thư và độ đầy đủ của audit log)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `internal/core/services/verification_service.go`, `tests/unit/verification_service_test.go`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Kiểm tra thu hồi & hết hạn trong `verifyPdf` phụ thuộc `sigData.SigningTime` và dùng `.After`:**
   * `verifyPdf` đang dùng `sigData.SigningTime.After(*cert.InvalidatedFrom)` và `sigData.SigningTime.After(cert.ExpiresAt)`. Nếu `pdfsign` trả `time.Time{}` (năm `0001`), phép `.After` luôn là `false` $\rightarrow$ bỏ lọt chứng thư đã thu hồi/hết hạn.
   * Ngoài ra, cả `verifyPdf` và `verifyJws` đều dùng `.After` (`>`), bỏ lọt trường hợp `doc.CreatedAt` trùng đúng mốc `InvalidatedFrom` hoặc `ExpiresAt`.
   * **Giải pháp:**
     - Sử dụng `doc.CreatedAt` (mốc thời gian máy chủ đáng tin cậy lưu trong PostgreSQL) làm nguồn sự thật duy nhất khi đối chiếu thu hồi và hết hạn cho cả `verifyPdf` và `verifyJws`.
     - Dùng `!doc.CreatedAt.Before(*cert.InvalidatedFrom)` (`>=`) và `!doc.CreatedAt.Before(cert.ExpiresAt)` (`>=`).
     - Trong `VerifyResult` của `verifyPdf`, dùng `&doc.CreatedAt` (mốc thời gian chuẩn từ hệ thống) thay vì `&sigData.SigningTime` có thể là `0001-01-01`.
2. **Ghi sai `SubmittedHash` khi file không hợp lệ:**
   * `verifyPdf` nhánh `VerifyPdfPades` lỗi đang ghi `hex.EncodeToString(input.FileBytes[:min(32, len(input.FileBytes))])` (32 byte đầu `%PDF-...`).
   * `verifyJws` nhánh `verifiedData == nil` đang ghi `hex.EncodeToString(sha256.New().Sum(nil))` (hash của chuỗi rỗng `e3b0c44...`).
   * **Giải pháp:**
     - Tạo helper `sha256Hex(data []byte) string` dùng `sha256.Sum256(data)`.
     - Nhánh `VerifyPdfPades` lỗi ghi `sha256Hex(input.FileBytes)`.
     - Nhánh `verifyJws` khi `verifiedData == nil` ưu tiên dùng `hex.EncodeToString(initialData.PayloadDigest)` nếu có, ngược lại dùng `sha256Hex(input.FileBytes)`.
3. **Thiếu audit log ở 5 nhánh return sớm của `verifyJws`:**
   * Các nhánh JWS sai số phần tử `.`, thiếu `jti`, không tìm thấy `doc`, không tìm thấy `cert`, lỗi parse PEM đều trả `UNKNOWN_SIGNATURE` mà không ghi `verification_logs`.
   * **Giải pháp:**
     - Tạo helper `recordUnknownVerificationLog(ctx, docID, submittedHash, method, input)` và gọi ở tất cả các nhánh `UNKNOWN_SIGNATURE` của `verifyJws` (đồng nhất với `verifyPdf`). Riêng khi đã tìm thấy `doc` nhưng lỗi `cert`/`pubKey`, đính kèm `SignedDocumentID: &doc.ID`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Verification Service | `[MODIFY]` | `src/crypto-engine/internal/core/services/verification_service.go` | Chuẩn hóa đối chiếu thời gian bằng `doc.CreatedAt` + `!Before(...)`, sửa `SubmittedHash`, thêm audit log đầy đủ cho `verifyJws`, xóa helper `min` thừa (Go 1.21+ đã có built-in `min`) |
| Unit Tests | `[MODIFY]` | `src/crypto-engine/tests/unit/verification_service_test.go` | Thêm test case: `SigningTime.IsZero()`, mốc trùng giây `doc.CreatedAt == InvalidatedFrom`, `SubmittedHash` chuẩn SHA-256 cho PDF lỗi & JWS lỗi, và kiểm tra `SaveVerificationLog` được gọi ở mọi nhánh `verifyJws` |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Các trạng thái trả về giữ nguyên theo chuẩn `docs/error_codes.md` (`VALID`, `TAMPERED_CONTENT`, `CERT_REVOKED`, `CERT_EXPIRED_AT_SIGNING`, `UNKNOWN_SIGNATURE`).

---

## 5. Performance & Background Offloading
* Tính `sha256.Sum256` chỉ thực hiện trên buffer đã đọc của request lỗi, chi phí không đáng kể; bộ đếm vẫn dùng atomic SQL `IncrementVerifyCount`.

---

## 6. Execution Checklist
- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (Revocation & Expiry):** Cập nhật `verifyPdf` và `verifyJws` dùng `doc.CreatedAt` và `!Before(...)`.
- [ ] **Bước 2 (SubmittedHash & Audit Log):** Sửa `SubmittedHash` bằng `sha256.Sum256` ở cả `verifyPdf` và `verifyJws`, bổ sung ghi `verification_logs` cho toàn bộ 5 nhánh return sớm ở `verifyJws`.
- [ ] **Bước 3 (Testing):** Bổ sung unit tests trong `verification_service_test.go`; chạy `go vet ./...` và `go test -v -race ./...`.
- [ ] **Bước 4 (Handover):** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Verify PDF & JWS hợp lệ với chứng thư active và `doc.CreatedAt < InvalidatedFrom` | `IsValid: true`, `ValidationStatus: VALID`, `SigningTime == &doc.CreatedAt` |
| **Edge / Boundary** | `VerifyPdfPades` trả `SigningTime: time.Time{}` nhưng chứng thư đã bị thu hồi trước `doc.CreatedAt` | `IsValid: false`, `ValidationStatus: CERT_REVOKED` (không bị bỏ lọt) |
| **Edge / Boundary** | `doc.CreatedAt.Equal(*cert.InvalidatedFrom)` hoặc `doc.CreatedAt.Equal(cert.ExpiresAt)` (cả PDF và JWS) | Trả `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING` |
| **Security / Failure** | Upload file PDF hỏng / không có chữ ký | `SubmittedHash` trong `verification_logs` là SHA-256 chuẩn 64 ký tự hex của `input.FileBytes` (không phải `%PDF-`) |
| **Security / Failure** | Verify JWS sai cấu trúc, JWS không có trong DB, hoặc JWS bị đổi `alg` làm `verifiedData == nil` | Luôn ghi `verification_logs` với `SubmittedHash` hợp lệ (không phải hash chuỗi rỗng `e3b0c44...`) |
