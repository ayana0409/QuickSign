# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## HIỂN THỊ NỘI DUNG VĂN BẢN JWS SAU KHI XÁC THỰC HỢP LỆ TRÊN `/verify`

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-23-VERIFY-JWS-PAYLOAD-PREVIEW`
* **File Kế Hoạch:** `docs/plans/active/2026-11-23-verify-jws-payload-preview.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành & nghiệm thu)*
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/web/` — Bổ sung bộ giải mã Base64URL UTF-8 an toàn cho payload JWS (`jws-input.ts`), quản lý trạng thái chỉ giải mã khi `VALID` trong `use-verification.ts`, tạo component `VerifiedJwsPayloadBox` (2 chế độ xem Bảng thông tin / JSON gốc + Sao chép), tích hợp vào `VerificationResultCard`, `/verify` và `/verify/[documentCode]`, cập nhật i18n `vi`/`en` và Vitest unit tests.
* **Không tác động tới:** `src/management/`, `src/crypto-engine/`, PostgreSQL Schema Migrations.

---

## 2. Mục Tiêu & Bối Cảnh

Chuỗi **JWS Compact Serialization** (`header.payload.signature`) được mã hóa Base64URL nên người kiểm tra không thể đọc bằng mắt thường. Nếu trang `/verify` chỉ thông báo `"Văn bản nguyên vẹn"` mà không hiển thị nội dung đã được ký, người kiểm tra không thể đối chiếu xem nội dung bên trong có đúng như đối tác tuyên bố hay không (*Security Illusion* phiên bản JWS).

### Nguyên tắc bảo mật bắt buộc
1. **Chỉ hiển thị khi chữ ký thực sự hợp lệ (`isValid === true && validationStatus === "VALID"`):**
   * Với mọi trạng thái lỗi (`TAMPERED_CONTENT`, `CERT_REVOKED`, `CERT_EXPIRED_AT_SIGNING`, `UNKNOWN_SIGNATURE`), **không giải mã và không hiển thị nội dung** để tránh người dùng tin nhầm dữ liệu giả mạo.
2. **Không hiển thị khi chỉ tra cứu mã QR (`CODE_EXISTS_UNVERIFIED_CONTENT`):**
   * Đảm bảo quyền riêng tư — chỉ người đang giữ tệp/chuỗi JWS gốc và tải lên xác thực thành công mới thấy nội dung.
3. **Chống XSS tuyệt đối:**
   * Mọi giá trị được render thuần qua React text nodes (`<pre>`, bảng Key–Value), tuyệt đối không dùng `dangerouslySetInnerHTML` hay tự biến giá trị thành liên kết bấm được.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Utils | `[MODIFY]` | `src/web/src/features/verification/utils/jws-input.ts` | Thêm `DecodedJwsPayload` và `decodeJwsPayload(jwsToken)` hỗ trợ Base64URL $\rightarrow$ UTF-8 (tiếng Việt chuẩn trên cả Browser & Node), bóc tách bảng `entries` cho JSON object và `formattedJson` |
| Hooks | `[MODIFY]` | `src/web/src/features/verification/hooks/use-verification.ts` | Lưu `verifiedJwsPayload` trong state **chỉ khi** `verifyJws` trả về `result.isValid && result.validationStatus === "VALID"`; tự xóa về `null` khi `reset`, lỗi, hoặc verify PDF/QR |
| UI Component | `[NEW]` | `src/web/src/features/verification/components/verified-jws-payload-box.tsx` | Khung hiển thị **"Nội dung đã được ký xác nhận"** hỗ trợ chuyển giữa **Bảng thông tin** và **JSON gốc**, nút **Sao chép**, cuộn gọn `max-h-72`, mobile-first ($\ge 44\text{px}$ touch targets) |
| Result Card & Pages | `[MODIFY]` | `src/web/src/features/verification/components/verification-result-card.tsx`, `src/web/src/app/(public)/verify/page.tsx`, `src/web/src/features/verification/components/qr-lookup-view.tsx` | Truyền `verifiedJwsPayload` xuống `VerificationResultCard` trên cả `/verify` và `/verify/[documentCode]` |
| i18n (`vi` & `en`) | `[MODIFY]` | `src/web/src/locales/vi/verify.json`, `src/web/src/locales/en/verify.json` | Thêm nhóm nhãn `result.signedPayload` và cập nhật `page.jws.loadFile` bổ sung `.jws` |
| Unit Tests | `[MODIFY]` | `src/web/tests/jws-input.test.ts` | Thêm test cho `decodeJwsPayload` (UTF-8 tiếng Việt, nested JSON, text thuần, token hỏng/rỗng) |

---

## 4. Error Codes Impact
* **Không thêm hoặc thay đổi mã lỗi backend.**

---

## 5. Performance & Background Offloading
* Giải mã Base64URL thực thi tức thì ở client-side (`O(n)`, dưới 1ms) ngay sau khi Go Crypto Engine trả kết quả `VALID`, không phát sinh thêm HTTP request nào.

---

## 6. Execution Checklist

- [x] **Bước 0:** Cập nhật trạng thái file plan sang `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1:** Bổ sung `decodeJwsPayload` trong `jws-input.ts` và thêm unit tests trong `tests/jws-input.test.ts`.
- [x] **Bước 2:** Cập nhật `use-verification.ts` lưu `verifiedJwsPayload` có điều kiện (`VALID` only).
- [x] **Bước 3:** Cập nhật `locales/{vi,en}/verify.json` và tạo component `verified-jws-payload-box.tsx`.
- [x] **Bước 4:** Tích hợp vào `verification-result-card.tsx`, `verify/page.tsx` và `qr-lookup-view.tsx`.
- [x] **Bước 5:** Chạy `npm run typecheck`, `npm run test`, `npm run build`, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/` và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Dán hoặc mở file `.jws` hợp lệ chứa tiếng Việt tại `/verify` | Trả `VALID` và hiển thị rõ khung **Nội dung đã được ký xác nhận** (tiếng Việt UTF-8 không lỗi font), chuyển mượt giữa Bảng thông tin / JSON gốc và Sao chép được |
| **Happy Path** | Mở trang `/verify/[documentCode]` rồi đối soát bằng file `.jws` khớp mã | Trả `VALID` và hiển thị nội dung đã ký |
| **Edge / Boundary** | Payload JWS chứa object/array lồng nhau hoặc chuỗi text thuần không phải JSON | Object lồng hiển thị gọn chuỗi JSON trong bảng; text thuần hiển thị trực tiếp trong `<pre>` không crash |
| **Edge / Boundary** | Payload rất dài hoặc xem trên màn hình mobile (`375px`) | Khung cuộn gọn `max-h-72`, không tràn ngang, nút chuyển chế độ & sao chép đạt chuẩn chạm $\ge 44\text{px}$ |
| **Security / Failure** | Sửa 1 ký tự trong payload JWS (`TAMPERED_CONTENT`) hoặc dùng chứng thư đã thu hồi (`CERT_REVOKED`) | **Không** hiển thị khung nội dung đã ký (`verifiedJwsPayload === null`) |
| **Security / Failure** | Payload JWS chứa chuỗi HTML/script độc hại (`<script>alert(1)</script>`) | Render hoàn toàn dưới dạng văn bản thuần, không thực thi script (chống XSS) |
| **Security / Failure** | Chỉ tra cứu mã QR (`/verify/[documentCode]`) chưa tải file JWS | **Không** hiển thị nội dung payload |
