# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## KIỂM TRA THU HỒI & HẾT HẠN CHỨNG THƯ (LTV) KHI TRA CỨU MÃ QR (`VerifyByCode`)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-5-VERIFY-BY-CODE-REVOCATION`
* **File Kế Hoạch:** `docs/plans/archived/2026-11-27-fix-5-verify-by-code-revocation-check.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành, kiểm thử Go & Next.js PASS 100% và lưu trữ)*
* **Mức Độ Ưu Tiên:** `MEDIUM` (An toàn nghiệp vụ Long-Term Validation khi quét QR)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `VerificationService.VerifyByCode` đối chiếu `cert.InvalidatedFrom` / `cert.ExpiresAt` với `doc.CreatedAt` theo LTV (tách thành helper dùng chung `evaluateCertificateAtSigning`), trả `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING` với `IsValid: false`, đặt `RevocationChecked: true` khi tra được chứng thư, ghi log `verification_logs` đúng trạng thái; cập nhật mô tả Swagger của `HandleVerifyByCode`.
  - `src/web/` — Chỉ hiện banner vàng `SecurityNoticeBanner` khi kết quả tra cứu là `CODE_EXISTS_UNVERIFIED_CONTENT`; chuyển tông `CERT_EXPIRED_AT_SIGNING` sang `danger` (đỏ) cho đồng bộ với `IsValid: false`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
* **Vấn đề:** `VerifyByCode` đã gọi `GetCertificateById` nhưng chỉ lấy `SubjectName`, luôn trả `IsValid: true`, `CODE_EXISTS_UNVERIFIED_CONTENT`, `RevocationChecked: false`. Khi chứng thư bị thu hồi lùi ngày (`InvalidatedFrom < doc.CreatedAt`), người quét QR vẫn thấy *"Mã tài liệu hợp lệ"*. Ở Web, `QrLookupView` luôn hiện banner vàng phía trên thẻ kết quả bất kể trạng thái.
* **Giải pháp (LTV, nhất quán với `verifyJws`):**
  1. `cert.InvalidatedFrom != nil && doc.CreatedAt.After(*cert.InvalidatedFrom)` $\rightarrow$ `IsValid: false`, `CERT_REVOKED`, `RevocationChecked: true`, không kèm `VerificationWarning`.
  2. `!cert.NeverExpires && doc.CreatedAt.After(cert.ExpiresAt)` $\rightarrow$ `IsValid: false`, `CERT_EXPIRED_AT_SIGNING`, `RevocationChecked: true`.
  3. Chứng thư còn hiệu lực tại thời điểm ký (kể cả bị thu hồi **sau** khi ký) $\rightarrow$ giữ `CODE_EXISTS_UNVERIFIED_CONTENT`, `IsValid: true`, `RevocationChecked: true`.
  4. Không tra được chứng thư $\rightarrow$ giữ hành vi cũ (`CODE_EXISTS_UNVERIFIED_CONTENT`, `RevocationChecked: false`).
  5. `verification_logs` ghi đúng `IsValid` / `ValidationStatus`; `IncrementVerifyCount` giữ `isTampered = false` (QR không đối soát nội dung).

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `Go` Core Service | `[MODIFY]` | `src/crypto-engine/internal/core/services/verification_service.go` | Thêm helper `evaluateCertificateAtSigning(cert, signingTime)`; áp dụng trong `VerifyByCode` và tái sử dụng ở `verifyPdf`/`verifyJws` (không đổi hành vi) |
| `Go` HTTP Handler (doc) | `[MODIFY]` | `src/crypto-engine/internal/adapters/inbound/http/verify_handler.go` | Cập nhật GoDoc/Swagger mô tả khả năng trả `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING` |
| `Go` Unit Tests | `[MODIFY]` | `src/crypto-engine/tests/unit/verification_service_test.go` | Test thu hồi trước/sau thời điểm ký, hết hạn trước lúc ký, không tìm thấy chứng thư; cập nhật assert `RevocationChecked` |
| `Next.js` View Model | `[MODIFY]` | `src/web/src/features/verification/utils/verification-view-model.ts` | `CERT_EXPIRED_AT_SIGNING` $\rightarrow$ tone `danger`; thêm `shouldShowQrSecurityNotice(status)` |
| `Next.js` QR View | `[MODIFY]` | `src/web/src/features/verification/components/qr-lookup-view.tsx` | Chỉ render `SecurityNoticeBanner` khi `shouldShowQrSecurityNotice` trả `true` |
| `Next.js` Tests | `[MODIFY]` | `src/web/tests/verification-view-model.test.ts` | Test tone mới và `shouldShowQrSecurityNotice` |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Tái sử dụng `CERT_REVOKED`, `CERT_EXPIRED_AT_SIGNING`, `CODE_EXISTS_UNVERIFIED_CONTENT` (đã có bản dịch `vi`/`en` trong `verify.json`).

---

## 5. Performance & Background Offloading
* Không phát sinh truy vấn mới: `VerifyByCode` vốn đã gọi `GetCertificateById`. Đánh giá LTV là phép so sánh thời gian trong RAM.

---

## 6. Execution Checklist

- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (`Go`):** Thêm `evaluateCertificateAtSigning`, áp dụng vào `VerifyByCode` (và refactor `verifyPdf`/`verifyJws` dùng chung); cập nhật GoDoc `HandleVerifyByCode`.
- [x] **Bước 2 (`Next.js`):** Cập nhật `verification-view-model.ts` và `qr-lookup-view.tsx`.
- [x] **Bước 3 (Testing):** Bổ sung test `Go` + `Vitest`; chạy `go vet ./...`, `go build ./cmd/server`, `go test -v ./internal/... ./tests/unit/...` (**54/54 PASS**), `tsc --noEmit` (0 lỗi), `vitest run` (**46/46 PASS**).
- [x] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và lưu trữ plan vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Quét QR văn bản ký bằng chứng thư `ACTIVE`, `NeverExpires` | `CODE_EXISTS_UNVERIFIED_CONTENT`, `IsValid: true`, `RevocationChecked: true`, có cảnh báo tải file |
| **Edge (LTV)** | Chứng thư bị thu hồi **sau** thời điểm ký | `CODE_EXISTS_UNVERIFIED_CONTENT`, `IsValid: true`, `RevocationChecked: true` |
| **Security / Failure** | Chứng thư bị thu hồi lùi ngày **trước** thời điểm ký | `CERT_REVOKED`, `IsValid: false`, `RevocationChecked: true`, log ghi `IsValid=false` |
| **Security / Failure** | Chứng thư có hạn đã hết hạn trước lúc ký | `CERT_EXPIRED_AT_SIGNING`, `IsValid: false`, `RevocationChecked: true` |
| **Edge** | Không tìm thấy chứng thư của tài liệu | `CODE_EXISTS_UNVERIFIED_CONTENT`, `RevocationChecked: false` |
| **UI** | Kết quả QR là `CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING` | Không hiện banner vàng; thẻ kết quả tông đỏ |
