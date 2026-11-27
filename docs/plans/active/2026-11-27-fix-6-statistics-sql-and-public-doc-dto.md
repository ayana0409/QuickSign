# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## TỐI ƯU SQL TỔNG HỢP CHO `StatisticsAppService` & BẢO VỆ METADATA NỘI BỘ Ở `DocumentsController.GetByCodeAsync`

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-6-STATS-SQL-AND-PUBLIC-DOC-DTO`
* **File Kế Hoạch:** `docs/plans/active/2026-11-27-fix-6-statistics-sql-and-public-doc-dto.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa sửa mã nguồn ứng dụng)*
* **Mức Độ Ưu Tiên:** `MEDIUM` (Hiệu năng bộ nhớ RAM & bảo mật dữ liệu công khai)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Thêm `GetUserStatsAsync(userId)` trên `ISignedDocumentRepository` / `EfCoreSignedDocumentRepository` (SQL `GroupBy` + `Sum` trực tiếp trên PostgreSQL, `.AsNoTracking()`), thêm `CountActiveByUserIdAsync(userId)` trên `IApiKeyRepository` / `EfCoreApiKeyRepository`, tối ưu `StatisticsAppService.GetMyOverviewStatsAsync`, tách `PublicDocumentLookupDto` (chỉ gồm `DocumentCode`, `DocumentName`, `DocType`, `CreatedAt`, `TotalVerifyCount`) cho `GET /api/v1/documents/code/{documentCode}` để không rò rỉ `UserId`, `CertificateId`, `ApiKeyId`, `StoragePath`, và chuẩn hóa kiểm tra `_currentUserService.IsAdmin` tại `DocumentAppService`.
  - `docs/` — Cập nhật mô tả response của mục `5.3` trong `docs/quicksign_api_specification.md`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
* **Vấn đề 1 (Nút thắt RAM & băng thông DB trên `/api/v1/stats/overview`):**
  * `StatisticsAppService.GetMyOverviewStatsAsync` đang gọi `GetListByUserIdAsync(userId, 0, int.MaxValue)` kéo toàn bộ hàng trăm/nghìn bản ghi `signed_documents` (bao gồm cả cột text `signature_value`) và danh sách `api_keys` lên RAM `.NET` chỉ để tính `Count` và `Sum`.
  * **Giải pháp:** Thêm 2 hàm tổng hợp SQL trực tiếp:
    * `ISignedDocumentRepository.GetUserStatsAsync(string userId, CancellationToken)` trả về `SystemDocumentStats` (dùng 1 câu SQL `COUNT`/`SUM` giống `GetSystemStatsAsync`).
    * `IApiKeyRepository.CountActiveByUserIdAsync(string userId, CancellationToken)` (lọc `UserId == userId && IsActive && (ExpiresAt == null || ExpiresAt > DateTimeOffset.UtcNow)`).
* **Vấn đề 2 (Lộ metadata nội bộ trên endpoint `[AllowAnonymous]`):**
  * `GET /api/v1/documents/code/{documentCode}` đang trả nguyên `SignedDocumentDto` chứa `UserId`, `CertificateId`, `ApiKeyId`, `StoragePath` (key S3 nội bộ), `OriginalHash`, `SignedHash`.
  * **Giải pháp:** Trả về DTO công khai rút gọn `PublicDocumentLookupDto` chỉ chứa thông tin tối thiểu an toàn (`DocumentCode`, `DocumentName`, `DocType`, `CreatedAt`, `TotalVerifyCount`), loại bỏ hoàn toàn mọi định danh nội bộ và đường dẫn S3. Đồng thời sửa `DocumentAppService` dòng 55 & 90 dùng `_currentUserService.IsAdmin` thay vì `IsInRole("Admin")`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Repositories Contract | `[MODIFY]` | `src/management/src/QuickSign.Domain/Repositories/ISignedDocumentRepository.cs`, `IApiKeyRepository.cs` | Thêm `GetUserStatsAsync(string userId, ...)` và `CountActiveByUserIdAsync(string userId, ...)` |
| EF Core Repositories | `[MODIFY]` | `src/management/src/QuickSign.EntityFrameworkCore/Repositories/EfCoreSignedDocumentRepository.cs`, `EfCoreApiKeyRepository.cs` | Triển khai 2 truy vấn tổng hợp SQL `.AsNoTracking()` (không load entity lên RAM) |
| Public DTO & Service Contract | `[NEW]` / `[MODIFY]` | `src/management/src/QuickSign.Application.Contracts/DTOs/Documents/PublicDocumentLookupDto.cs`, `Services/IDocumentAppService.cs` | Tạo `PublicDocumentLookupDto`; đổi kiểu trả về `IDocumentAppService.GetByCodeAsync` |
| Application Services & Controller | `[MODIFY]` | `StatisticsAppService.cs`, `DocumentAppService.cs`, `DocumentsController.cs` | Dùng SQL aggregate trong `StatisticsAppService`; map `PublicDocumentLookupDto` trong `DocumentAppService.GetByCodeAsync`; đổi `IsInRole("Admin")` $\rightarrow$ `IsAdmin` |
| Unit Tests & Docs | `[NEW]` / `[MODIFY]` | `QuickSign.Application.Tests/Documents/DocumentAppServiceTests.cs`, `Statistics/StatisticsAppServiceTests.cs`, `docs/quicksign_api_specification.md` | Test `GetMyOverviewStatsAsync` gọi SQL aggregate (không gọi `GetListByUserIdAsync`), test `GetByCodeAsync` không lộ trường nội bộ |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới.

---

## 5. Performance & Background Offloading
* Giảm từ `O(N)` bộ nhớ RAM & mạng (tải toàn bộ cột `signed_documents` của user) xuống `O(1)` (1 dòng kết quả tổng hợp từ PostgreSQL).

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (Repositories):** Bổ sung `GetUserStatsAsync` và `CountActiveByUserIdAsync` vào Domain Interfaces và EF Core Implementations.
- [ ] **Bước 2 (DTO & Services):** Tạo `PublicDocumentLookupDto`, cập nhật `StatisticsAppService`, `DocumentAppService`, `DocumentsController`.
- [ ] **Bước 3 (Testing & Docs):** Cập nhật/viết unit tests cho `StatisticsAppService` & `DocumentAppService`, cập nhật `docs/quicksign_api_specification.md`; chạy `dotnet build -c Release` & `dotnet test`.
- [ ] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | User gọi `GET /api/v1/stats/overview` | Trả về đúng số liệu tổng hợp; `GetUserStatsAsync` và `CountActiveByUserIdAsync` được gọi đúng 1 lần; `GetListByUserIdAsync` gọi `0` lần |
| **Edge / Boundary** | User chưa ký văn bản nào gọi `GET /api/v1/stats/overview` | Trả về toàn bộ chỉ số bằng `0` không lỗi null |
| **Security / Failure** | Khách ẩn danh gọi `GET /api/v1/documents/code/{code}` | Trả `200 OK` dạng `PublicDocumentLookupDto` — hoàn toàn không chứa `userId`, `certificateId`, `apiKeyId`, `storagePath` |
