# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## KIỂM TRA QUOTA CHỨNG THƯ TRƯỚC KHI GỌI VAULT & LOẠI TRỪ CHỨNG THƯ HẾT HẠN KHI ĐẾM ACTIVE

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-3-CERT-QUOTA-AND-VAULT-PRECHECK`
* **File Kế Hoạch:** `docs/plans/active/2026-11-27-fix-3-certificate-quota-and-vault-precheck.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa sửa mã nguồn ứng dụng)*
* **Mức Độ Ưu Tiên:** `MEDIUM` (Logic nghiệp vụ & chống gọi Vault dư thừa)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Bổ sung `EnsureActiveQuotaNotExceededAsync` trên `ICertificateManager`/`CertificateManager`, gọi pre-check trong `CertificateAppService.IssueCertificateAsync` trước khi gọi gRPC tạo khóa trên Vault (vẫn giữ `try/catch` compensating rollback khi đua tranh đồng thời), sửa `EfCoreCertificateRepository.CountActiveByUserIdAsync` và `CountAllActiveAsync` thêm điều kiện `(x.NeverExpires || x.ExpiresAt > DateTimeOffset.UtcNow)`, và bổ sung unit tests.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
* **Vấn đề 1 (Thứ tự gọi Vault):** Hiện tại `IssueCertificateAsync` đã bọc `_certificateManager.CreateAsync` trong `try/catch` xóa khóa Vault, nhưng vẫn sinh khóa RSA-2048 và ghi vào Vault trước rồi mới phát hiện đã đủ 5 chứng thư để gọi xóa ngược lại (tốn tài nguyên và rủi ro mất mạng lúc rollback).
  * **Giải pháp:** Gọi `_certificateManager.EnsureActiveLimitAsync(userId, cancellationToken)` **trước** bước `GenerateCertificateKeyPairAsync` để fail-fast ngay lập tức với `400 MAX_ACTIVE_CERTS_REACHED` mà không chạm tới gRPC/Vault; vẫn giữ kiểm tra lần 2 + compensating transaction phòng trường hợp 2 request đồng thời (race condition).
* **Vấn đề 2 (Đếm nhầm chứng thư đã quá hạn):** `CountActiveByUserIdAsync` và `CountAllActiveAsync` chỉ kiểm tra `x.Status == CertificateStatusType.Active`, khiến chứng thư có `ExpiresAt <= UtcNow` (không gắn `NeverExpires`) vẫn chiếm mất 1/5 slot và làm sai KPI Admin `activeCertificates`.
  * **Giải pháp:** Thêm điều kiện `(x.NeverExpires || x.ExpiresAt > now)` vào cả hai hàm đếm SQL trên `EfCoreCertificateRepository`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Domain Service Contract | `[MODIFY]` | `src/management/src/QuickSign.Domain/Certificates/ICertificateManager.cs` | Thêm `Task EnsureActiveLimitAsync(string userId, CancellationToken cancellationToken = default)` |
| Domain Service Impl | `[MODIFY]` | `src/management/src/QuickSign.Domain/Certificates/CertificateManager.cs` | Tách logic kiểm tra quota thành `EnsureActiveLimitAsync` và gọi tái sử dụng bên trong `CreateAsync` |
| Application Service | `[MODIFY]` | `src/management/src/QuickSign.Application/Services/CertificateAppService.cs` | Gọi `await _certificateManager.EnsureActiveLimitAsync(userId, cancellationToken)` trước khi gọi `_cryptoEngineGrpcService.GenerateCertificateKeyPairAsync(...)` |
| EF Core Repository | `[MODIFY]` | `src/management/src/QuickSign.EntityFrameworkCore/Repositories/EfCoreCertificateRepository.cs` | Cập nhật `CountActiveByUserIdAsync` và `CountAllActiveAsync` lọc thêm `&& (x.NeverExpires || x.ExpiresAt > DateTimeOffset.UtcNow)` |
| Unit Tests | `[MODIFY]` | `src/management/test/QuickSign.Application.Tests/Certificates/CertificateAppServiceTests.cs`, `src/management/test/QuickSign.Domain.Tests/Certificates/CertificateManagerTests.cs` | Kiểm thử fail-fast không gọi gRPC khi đủ 5 chứng thư; kiểm thử chứng thư hết hạn không chiếm quota |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Tái sử dụng `MAX_ACTIVE_CERTS_REACHED` (`400`).

---

## 5. Performance & Background Offloading
* Loại bỏ hoàn toàn 2 lần gọi mạng gRPC + thao tác sinh khóa RSA-2048 + ghi/xóa HashiCorp Vault trong trường hợp user đã chạm ngưỡng 5 chứng thư.

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (Domain):** Thêm `EnsureActiveLimitAsync` vào `ICertificateManager` và `CertificateManager`.
- [ ] **Bước 2 (Application & EF Core):** Gọi pre-check trong `CertificateAppService.IssueCertificateAsync` trước gRPC; bổ sung lọc `NeverExpires || ExpiresAt > now` trong `EfCoreCertificateRepository`.
- [ ] **Bước 3 (Testing):** Bổ sung unit tests xác nhận `GenerateCertificateKeyPairAsync` được gọi `Times.Never` khi đủ quota; chạy `dotnet build -c Release` & `dotnet test`.
- [ ] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và lưu trữ plan vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | User có 4 chứng thư active + 2 chứng thư `Status = Active` nhưng đã quá `ExpiresAt` | `CountActiveByUserIdAsync` trả về `4`; cấp mới thành công chứng thư thứ 5 |
| **Edge / Boundary** | User có 5 chứng thư `NeverExpires = true` đang active và gọi `IssueCertificateAsync` | Ném `400 MAX_ACTIVE_CERTS_REACHED` ngay trước bước gọi gRPC (`GenerateCertificateKeyPairAsync` gọi `0` lần) |
| **Security / Failure** | Race condition: pre-check qua nhưng `CreateAsync` phát hiện đạt 5 do request song song | Khối `try/catch` vẫn gọi `DeleteCertificateKeyPairAsync` xóa khóa trên Vault sạch sẽ |
