# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## KIỂM TRA QUOTA CHỨNG THƯ TRƯỚC KHI GỌI VAULT & LOẠI TRỪ CHỨNG THƯ HẾT HẠN KHI ĐẾM ACTIVE

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-3-CERT-QUOTA-AND-VAULT-PRECHECK`
* **File Kế Hoạch:** `docs/plans/archived/2026-11-27-fix-3-certificate-quota-and-vault-precheck.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành, kiểm thử 73/73 PASS và lưu trữ)*
* **Mức Độ Ưu Tiên:** `MEDIUM` (Logic nghiệp vụ, tối ưu Vault & tính chính xác quota/trạng thái)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Bổ sung `EnsureActiveLimitAsync` trên `ICertificateManager`/`CertificateManager`, gọi pre-check trong `CertificateAppService.IssueCertificateAsync` trước khi gọi gRPC tạo khóa trên Vault (vẫn giữ khối `try/catch` compensating rollback khi có race condition), cập nhật `EfCoreCertificateRepository` (`CountActiveByUserIdAsync`, `CountAllActiveAsync`, và bộ lọc trạng thái `ApplyAdminFilter`) lọc điều kiện `(x.NeverExpires || x.ExpiresAt > DateTimeOffset.UtcNow)`, đồng bộ trạng thái hiệu lực `Expired` trong `QuickSignApplicationAutoMapperProfile`, và bổ sung unit tests.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
* **Vấn đề 1 (Thứ tự gọi Vault khi cấp mới chứng thư):** Hiện tại `IssueCertificateAsync` đã bọc `_certificateManager.CreateAsync` trong `try/catch` xóa khóa Vault, nhưng vẫn gọi gRPC sang Go sinh cặp khóa RSA/ECDSA và ghi Private Key vào Vault **trước**, sau đó mới kiểm tra giới hạn 5 chứng thư rồi gọi xóa ngược lại. Điều này lãng phí tài nguyên sinh khóa và tạo rủi ro orphan key nếu mạng gặp sự cố ngay lúc xóa bù.
  * **Giải pháp:** Tách bước kiểm tra quota ra hàm `ICertificateManager.EnsureActiveLimitAsync(userId, cancellationToken)` và gọi **ngay trước** `GenerateCertificateKeyPairAsync` để fail-fast với `400 MAX_ACTIVE_CERTS_REACHED` mà không chạm tới gRPC/Vault; đồng thời vẫn giữ kiểm tra lần 2 trong `CreateAsync` + compensating transaction để bảo vệ an toàn khi 2 request chạy song song (race condition).
* **Vấn đề 2 (Đếm nhầm chứng thư đã quá hạn vào quota & KPI & DTO):**
  * `EfCoreCertificateRepository.CountActiveByUserIdAsync` và `CountAllActiveAsync` hiện chỉ kiểm tra `x.Status == CertificateStatusType.Active`. Vì không có job nền chuyển trạng thái DB từ `Active` $\rightarrow$ `Expired`, các chứng thư có hạn đã quá `ExpiresAt` vẫn bị tính vào hạn mức `5/5`, làm sai KPI `activeCertificates` trên Dashboard & Admin, và trả `Status = Active` ra UI (khiến nút tạo mới bị khóa oan).
  * **Giải pháp:**
    1. Bổ sung điều kiện `(x.NeverExpires || x.ExpiresAt > now)` vào `CountActiveByUserIdAsync` và `CountAllActiveAsync`.
    2. Cập nhật `ApplyAdminFilter` (lọc `Active` và `Expired`) trên `EfCoreCertificateRepository` và ánh xạ `Status` hiệu lực trong `QuickSignApplicationAutoMapperProfile` (`Active` đã quá hạn không gắn `NeverExpires` $\rightarrow$ `Expired`) để DTO, bộ lọc Admin và UI Web đồng bộ 100% với quota thực tế.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Domain Service Contract | `[MODIFY]` | `src/management/src/QuickSign.Domain/Certificates/ICertificateManager.cs` | Thêm `Task EnsureActiveLimitAsync(string userId, CancellationToken cancellationToken = default)` |
| Domain Service Impl | `[MODIFY]` | `src/management/src/QuickSign.Domain/Certificates/CertificateManager.cs` | Triển khai `EnsureActiveLimitAsync` và tái sử dụng bên trong `CreateAsync` (không lặp logic) |
| Application Service | `[MODIFY]` | `src/management/src/QuickSign.Application/Services/CertificateAppService.cs` | Gọi `await _certificateManager.EnsureActiveLimitAsync(userId, cancellationToken)` trước `GenerateCertificateKeyPairAsync`; giữ `try/catch` compensating rollback |
| AutoMapper Profile | `[MODIFY]` | `src/management/src/QuickSign.Application/Mappings/QuickSignApplicationAutoMapperProfile.cs` | Map trạng thái hiệu lực `Expired` cho chứng thư `Active` nhưng `!NeverExpires && ExpiresAt <= UtcNow` |
| EF Core Repository | `[MODIFY]` | `src/management/src/QuickSign.EntityFrameworkCore/Repositories/EfCoreCertificateRepository.cs` | Bổ sung `&& (x.NeverExpires || x.ExpiresAt > now)` vào `CountActiveByUserIdAsync`, `CountAllActiveAsync`, và chuẩn hóa `ApplyAdminFilter` cho `Active`/`Expired` |
| Unit Tests | `[MODIFY]` | `src/management/test/QuickSign.Application.Tests/Certificates/CertificateAppServiceTests.cs`, `src/management/test/QuickSign.Domain.Tests/Certificates/CertificateManagerTests.cs` | Kiểm thử fail-fast (`GenerateCertificateKeyPairAsync` = `Times.Never`), race condition vẫn rollback Vault (`DeleteCertificateKeyPairAsync` = `Times.Once`), và test `EnsureActiveLimitAsync` ở Domain |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Tái sử dụng `MAX_ACTIVE_CERTS_REACHED` (`400`).

---

## 5. Performance & Background Offloading
* Loại bỏ hoàn toàn 2 lần gọi mạng gRPC + thao tác sinh khóa bất đối xứng + ghi/xóa HashiCorp Vault trong trường hợp user đã chạm ngưỡng 5 chứng thư đang hoạt động.
* Truy vấn SQL đếm quota giữ nguyên `COUNT(*)` trên index `user_id` của bảng `certificates`.

---

## 6. Execution Checklist

- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Domain):** Thêm `EnsureActiveLimitAsync` vào `ICertificateManager` và `CertificateManager`.
- [x] **Bước 2 (Application & Mapping):** Gọi pre-check trong `CertificateAppService.IssueCertificateAsync` trước gRPC; map trạng thái hiệu lực `Expired` tại `QuickSignApplicationAutoMapperProfile`.
- [x] **Bước 3 (EF Core Repository):** Bổ sung lọc `NeverExpires || ExpiresAt > now` trong `CountActiveByUserIdAsync`, `CountAllActiveAsync` và `ApplyAdminFilter` tại `EfCoreCertificateRepository`.
- [x] **Bước 4 (Testing):** Bổ sung unit tests ở `Domain.Tests` & `Application.Tests`; chạy `dotnet build -c Release -m:1 --no-restore` & `dotnet test -c Release -m:1 --no-build` (**73/73 PASS**).
- [x] **Bước 5 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và lưu trữ plan vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | User còn slot (`< 5`) gọi `IssueCertificateAsync` | Pre-check qua, gọi `GenerateCertificateKeyPairAsync` 1 lần và cấp thành công |
| **Edge / Boundary** | User có 4 chứng thư active còn hạn + 2 chứng thư `Status = Active` nhưng đã quá `ExpiresAt` | `CountActiveByUserIdAsync` trả về `4`; DTO map thành `Expired`; user cấp được chứng thư mới |
| **Security / Failure** | User đã đủ 5 chứng thư còn hạn (`NeverExpires = true` hoặc `ExpiresAt > now`) gọi `IssueCertificateAsync` | Pre-check ném `400 MAX_ACTIVE_CERTS_REACHED` ngay trước gRPC (`GenerateCertificateKeyPairAsync` gọi `0` lần, không tạo orphan key trên Vault) |
| **Security / Failure** | Race condition: 2 request song song qua pre-check ở slot thứ 5, request thứ 2 thất bại ở `CreateAsync` | Khối `try/catch` gọi `DeleteCertificateKeyPairAsync` 1 lần để xóa khóa thừa trên Vault |
