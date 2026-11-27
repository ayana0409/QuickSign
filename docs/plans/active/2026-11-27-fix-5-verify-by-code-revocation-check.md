# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## KIỂM TRA THU HỒI & HẾT HẠN CHỨNG THƯ TRONG TRA CỨU MÃ QR (`VerifyByCode`)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-5-VERIFY-BY-CODE-REVOCATION`
* **File Kế Hoạch:** `docs/plans/active/2026-11-27-fix-5-verify-by-code-revocation-check.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa sửa mã nguồn ứng dụng)*
* **Mức Độ Ưu Tiên:** `MEDIUM` (An toàn nghiệp vụ Long-Term Validation khi quét QR)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — Cập nhật `VerificationService.VerifyByCode` đối chiếu `cert.InvalidatedFrom` và `cert.ExpiresAt` (khi `!cert.NeverExpires`) với `doc.CreatedAt` theo đúng chuẩn Long-Term Validation (LTV), trả `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING` kèm `IsValid: false` và `RevocationChecked: true` nếu chứng thư không hợp lệ tại thời điểm ký; đồng thời đọc `ApiKeyIDContextKey` cho `HandleVerifyByCode` nếu có để ghi log audit đồng nhất.
  - `src/web/` — Kiểm tra luồng hiển thị `VerificationResultCard` trên `/verify/[documentCode]` đảm bảo khi `lookupDocumentCode` trả `CERT_REVOKED` hoặc `CERT_EXPIRED_AT_SIGNING` sẽ hiển thị cảnh báo đỏ rõ ràng (không hiện banner vàng "Mã hợp lệ") và vẫn giữ nút cho phép tải tệp đối soát nếu cần.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
* **Vấn đề:** Hiện tại `VerificationService.VerifyByCode` (`verification_service.go` dòng 293–327) đã truy vấn được `cert` nhưng bỏ qua kiểm tra `cert.InvalidatedFrom` và `cert.ExpiresAt`, luôn trả `IsValid: true`, `ValidationStatus: CODE_EXISTS_UNVERIFIED_CONTENT`, `RevocationChecked: false`. Khi quản trị viên thu hồi khẩn cấp chứng thư lùi ngày (`InvalidatedFrom < doc.CreatedAt`), người quét mã QR vẫn nhìn thấy *"Mã tài liệu hợp lệ trên hệ thống"*.
* **Giải pháp (Tuân thủ Long-Term Validation — LTV):**
  1. Nếu chứng thư tồn tại và **`cert.InvalidatedFrom != nil && doc.CreatedAt.After(*cert.InvalidatedFrom)`** $\rightarrow$ trả `IsValid: false`, `ValidationStatus: CERT_REVOKED`, `RevocationChecked: true`, cảnh báo chứng thư đã bị thu hồi trước thời điểm ký tài liệu này.
  2. Nếu **`!cert.NeverExpires && doc.CreatedAt.After(cert.ExpiresAt)`** $\rightarrow$ trả `IsValid: false`, `ValidationStatus: CERT_EXPIRED_AT_SIGNING`, `RevocationChecked: true`.
  3. Nếu chứng thư thu hồi **sau** thời điểm ký (`doc.CreatedAt <= *cert.InvalidatedFrom`, tức văn bản ký trước sự cố lộ khóa) hoặc đang `ACTIVE` $\rightarrow$ vẫn giữ `ValidationStatus: CODE_EXISTS_UNVERIFIED_CONTENT`, `RevocationChecked: true` (tuân thủ nguyên tắc LTV + Anti-Security-Illusion trong ADR 0001 §6).
  4. Ghi đúng `IsValid` và `ValidationStatus` vào `verification_logs`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `Go` Core Service | `[MODIFY]` | `src/crypto-engine/internal/core/services/verification_service.go` | Bổ sung kiểm tra `cert.InvalidatedFrom` & `!cert.NeverExpires && cert.ExpiresAt` trong `VerifyByCode`; đặt `RevocationChecked: true` khi đã tra cứu được chứng thư; ghi log đúng trạng thái |
| `Go` Unit Tests | `[MODIFY]` | `src/crypto-engine/tests/unit/verification_service_test.go` | Bổ sung test cases: chứng thư bị thu hồi trước lúc ký (`CERT_REVOKED`), chứng thư bị thu hồi sau lúc ký (LTV vẫn trả `CODE_EXISTS_UNVERIFIED_CONTENT`), chứng thư hết hạn trước lúc ký (`CERT_EXPIRED_AT_SIGNING`) |
| `Next.js` View Model & Tests | `[MODIFY]` (nếu cần) | `src/web/src/features/verification/utils/verification-view-model.ts`, `src/web/tests/verification-view-model.test.ts` | Xác nhận và bổ sung test map `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING` từ QR lookup sang trạng thái cảnh báo đỏ đúng ngữ nghĩa |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Tái sử dụng `CERT_REVOKED`, `CERT_EXPIRED_AT_SIGNING`, `CODE_EXISTS_UNVERIFIED_CONTENT`.

---

## 5. Performance & Background Offloading
* Không phát sinh thêm câu truy vấn PostgreSQL nào (hàm `VerifyByCode` hiện đã gọi sẵn `GetCertificateById` để lấy `SubjectName`).

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (`Go`):** Cập nhật logic kiểm tra LTV trong `VerificationService.VerifyByCode`.
- [ ] **Bước 2 (`Next.js`):** Kiểm tra `verification-view-model.ts` và UI kết quả QR cho trạng thái `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING`.
- [ ] **Bước 3 (Testing):** Bổ sung unit tests ở `Go` và `Vitest`; chạy `go test -v -race ./...` và `npm run test`.
- [ ] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và lưu trữ plan vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Quét QR văn bản ký bằng chứng thư đang `ACTIVE` | Trả `CODE_EXISTS_UNVERIFIED_CONTENT`, `RevocationChecked: true`, cảnh báo tải file đối soát |
| **Edge / Boundary (LTV)** | Chứng thư bị thu hồi **sau** thời điểm ký (`doc.CreatedAt < InvalidatedFrom`) | Trả `CODE_EXISTS_UNVERIFIED_CONTENT`, `RevocationChecked: true` (văn bản lịch sử vẫn hợp lệ theo LTV) |
| **Security / Failure** | Chứng thư bị thu hồi lùi ngày **trước** thời điểm ký (`doc.CreatedAt > InvalidatedFrom`) | Trả `IsValid: false`, `ValidationStatus: CERT_REVOKED`, `RevocationChecked: true` |
| **Security / Failure** | Chứng thư có hạn và đã hết hạn trước lúc ký (`!NeverExpires && doc.CreatedAt > ExpiresAt`) | Trả `IsValid: false`, `ValidationStatus: CERT_EXPIRED_AT_SIGNING`, `RevocationChecked: true` |
