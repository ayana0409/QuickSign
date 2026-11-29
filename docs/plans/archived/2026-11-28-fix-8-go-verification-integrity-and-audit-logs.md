# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-8: CHUẨN HÓA KIỂM TRA THU HỒI, SUBMITTED HASH & AUDIT LOG TRONG `VerificationService` (GO CRYPTO ENGINE)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-8-GO-VERIFICATION-INTEGRITY`
* **File Kế Hoạch:** `docs/plans/archived/2026-11-28-fix-8-go-verification-integrity-and-audit-logs.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành, kiểm thử Go PASS 100% và lưu trữ)*
* **Mức Độ Ưu Tiên:** `HIGH` (Tính toàn vẹn mật mã học, kiểm tra thu hồi chứng thư và độ đầy đủ của audit log)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `internal/core/services/verification_service.go`, `tests/unit/verification_service_test.go`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Kiểm tra thu hồi & hết hạn trong `verifyPdf` phụ thuộc `sigData.SigningTime` và dùng `.After`:**
   * `verifyPdf` trước đây dùng `sigData.SigningTime.After(...)`. Nếu parser trả `time.Time{}` (năm `0001`), phép `.After` luôn là `false` $\rightarrow$ bỏ lọt chứng thư đã thu hồi/hết hạn; đồng thời `.After` bỏ lọt mốc trùng giây (`==`).
   * **Giải pháp:** Dùng `doc.CreatedAt` (mốc thời gian máy chủ PostgreSQL) làm nguồn sự thật duy nhất và dùng `!signingTime.Before(...)` (`>=`) trong `evaluateCertificateAtSigning`; trả `&doc.CreatedAt` trong `VerifyResult` của `verifyPdf`.
2. **Ghi sai `SubmittedHash` khi file không hợp lệ:**
   * `verifyPdf` nhánh `VerifyPdfPades` lỗi trước đây ghi 32 byte đầu `%PDF-...`; `verifyJws` nhánh `verifiedData == nil` ghi hash chuỗi rỗng (`e3b0c44...`).
   * **Giải pháp:** Dùng helper `sha256Hex(input.FileBytes)` cho PDF lỗi và ưu tiên `initialData.PayloadDigest` (fallback `sha256Hex(input.FileBytes)`) cho JWS lỗi.
3. **Thiếu audit log ở 5 nhánh return sớm của `verifyJws`:**
   * **Giải pháp:** Gọi helper `recordUnknownVerificationLog` ở cả 5 nhánh `UNKNOWN_SIGNATURE` của `verifyJws`, đính kèm `SignedDocumentID: &doc.ID` khi đã tra được `doc`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Verification Service | `[MODIFY]` | `src/crypto-engine/internal/core/services/verification_service.go` | Chuẩn hóa đối chiếu thời gian bằng `doc.CreatedAt` + `!Before(...)`, sửa `SubmittedHash`, thêm audit log đầy đủ cho `verifyJws`, xóa helper `min` thừa |
| Unit Tests | `[MODIFY]` | `src/crypto-engine/tests/unit/verification_service_test.go` | Test `SigningTime.IsZero()`, mốc trùng giây `doc.CreatedAt == InvalidatedFrom` / `ExpiresAt`, `SubmittedHash` chuẩn SHA-256 cho PDF lỗi & JWS lỗi, và `SaveVerificationLog` ở mọi nhánh `verifyJws` |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Các trạng thái trả về giữ nguyên theo chuẩn `docs/error_codes.md`.

---

## 5. Performance & Background Offloading
* Tính `sha256.Sum256` chỉ thực hiện trên buffer đã đọc của request lỗi; bộ đếm vẫn dùng atomic SQL `IncrementVerifyCount`.

---

## 6. Execution Checklist
- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Revocation & Expiry):** Cập nhật `verifyPdf` và `verifyJws` dùng `doc.CreatedAt` và `!Before(...)`.
- [x] **Bước 2 (SubmittedHash & Audit Log):** Sửa `SubmittedHash` bằng `sha256.Sum256` ở cả `verifyPdf` và `verifyJws`, bổ sung ghi `verification_logs` cho toàn bộ 5 nhánh return sớm ở `verifyJws`.
- [x] **Bước 3 (Testing):** Bổ sung unit tests trong `verification_service_test.go`; chạy `go vet ./...`, `go build ./cmd/server` và `go test -v ./internal/... ./tests/unit/...`.
- [x] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Verify PDF & JWS hợp lệ với chứng thư active và `doc.CreatedAt < InvalidatedFrom` | `IsValid: true`, `ValidationStatus: VALID`, `SigningTime == &doc.CreatedAt` |
| **Edge / Boundary** | `VerifyPdfPades` trả `SigningTime: time.Time{}` nhưng chứng thư đã bị thu hồi trước `doc.CreatedAt` | `IsValid: false`, `ValidationStatus: CERT_REVOKED` (không bị bỏ lọt) |
| **Edge / Boundary** | `doc.CreatedAt.Equal(*cert.InvalidatedFrom)` hoặc `doc.CreatedAt.Equal(cert.ExpiresAt)` (cả PDF và JWS) | Trả `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING` |
| **Security / Failure** | Upload file PDF hỏng / không có chữ ký | `SubmittedHash` trong `verification_logs` là SHA-256 chuẩn 64 ký tự hex của `input.FileBytes` |
| **Security / Failure** | Verify JWS sai cấu trúc, JWS không có trong DB, hoặc JWS bị đổi `alg` làm `verifiedData == nil` | Luôn ghi `verification_logs` với `SubmittedHash` hợp lệ |
