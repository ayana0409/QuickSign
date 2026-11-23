# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## PHASE 3 — BƯỚC 3.4 / 4: PHÂN HỆ QUẢN TRỊ HỆ THỐNG `(admin)`

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-23-WEB-PHASE3-STEP4-ADMIN`
* **File Kế Hoạch:** `docs/plans/active/2026-11-23-web-phase3-step4-admin.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — tuyệt đối chưa viết code ứng dụng)*
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Hoàn thiện `AdminAppService` (truy vấn thống kê SQL tổng hợp thật toàn sàn thay vì DTO rỗng), bổ sung `GET /api/v1/admin/certificates` (phân trang, lọc trạng thái, tìm kiếm), đồng bộ hóa thuộc tính `IsAdmin` trên `ICurrentUserService` cho cả `Admin` / `admin` / `sso-admin`, và bổ sung unit tests `AdminAppServiceTests`.
  - `src/web/` — Xây dựng trọn vẹn phân hệ `(admin)` (`(admin)/layout.tsx` với Admin Guard, `/admin/statistics`, `/admin/certificates`), bổ sung mục chuyển hướng Quản trị trên `(dashboard)/layout.tsx` (ẩn với user thường), tạo `admin.service.ts`, từ điển `locales/{vi,en}/admin.json`, preset Tailwind tập trung trong `ui.styles.ts`, và Vitest unit tests.
  - `docs/` — Cập nhật `docs/quicksign_api_specification.md` để đặc tả endpoint mới `GET /api/v1/admin/certificates`.
* **Không tác động tới:** `src/crypto-engine/`, PostgreSQL Schema Migrations (không cần thay đổi bảng hay cột cơ sở dữ liệu).

---

## 2. Mục Tiêu & Bối Cảnh

Hoàn thiện phân hệ cuối cùng trong lộ trình 4 bước của **Phase 3 — QuickSign Web Portal** theo `docs/quicksign_software_architecture.md` (§4) và `docs/quicksign_system_specification.md`:
1. **Bảo Vệ Quyền Quản Trị Hai Lớp (Frontend UX Guard + Backend RBAC)**:
   * `src/web`: `(admin)/layout.tsx` chặn người dùng chưa đăng nhập (chuyển `/login`) và chặn người dùng không có quyền Admin (hiển thị trang `403` thân thiện kèm nút quay về `/overview`).
   * `src/management`: Đồng bộ kiểm tra quyền `Admin` / `admin` / `sso-admin` xuyên suốt từ `[Authorize(Roles = "Admin,admin,sso-admin")]` trên `AdminController` xuống `ICurrentUserService.IsAdmin` tại `AdminAppService` và `CertificateAppService`.
2. **Thống Kê Toàn Nền Tảng (`/admin/statistics`)**:
   * Khắc phục việc `AdminAppService.GetSystemOverviewStatsAsync` đang trả về `new DashboardOverviewStatsDto()` rỗng.
   * Hiển thị 4 chỉ số KPI tổng quan toàn sàn theo bố cục **F-Pattern**, kết hợp chỉ số chất lượng xác thực (tỷ lệ xác thực duy nhất, tỷ lệ cảnh báo chỉnh sửa) và quy mô tài nguyên đang hoạt động (chứng thư, khóa kết nối).
3. **Quản Trị & Thu Hồi Khẩn Cấp Chứng Thư (`/admin/certificates`)**:
   * Hỗ trợ **2 kịch bản vận hành thực tế**:
     1. **Thu hồi khẩn cấp theo Mã Chứng Thư (GUID)**: Dán trực tiếp GUID từ cảnh báo sự cố $\rightarrow$ xem trước thông tin chủ sở hữu & số sê-ri qua `GET /api/v1/certificates/{id}` $\rightarrow$ xác nhận thu hồi.
     2. **Quản lý danh sách chứng thư toàn hệ thống**: Lọc theo trạng thái (`Tất cả`, `Đang hoạt động`, `Đã hết hạn`, `Đã thu hồi`), tìm kiếm theo tên chủ thể / số sê-ri / mã người dùng, phân trang, xem thông số kỹ thuật trong `<details>`, và bấm thu hồi trực tiếp.

### Quy chuẩn tuân thủ (`AGENT.md`)
* **9-Project ABP Layered Structure (§1.2)**: Mọi Interface và Implementation ở `.NET` đặt đúng tầng dự án (`Domain`, `Application.Contracts`, `Application`, `EntityFrameworkCore`, `Infrastructure`, `HttpApi`). `QuickSign.HttpApi` chỉ tham chiếu `QuickSign.Application.Contracts`.
* **English Comments Only & Zero Dead Code (§2 Step 3)**: 100% comment và code bằng tiếng Anh, không để lại code thừa.
* **Ngôn ngữ tự nhiên, không máy móc (§4.4)**: 100% chữ giao diện tách vào `src/web/src/locales/{vi,en}/admin.json`, không hardcode text trong JSX.
* **Mobile-First & Progressive Disclosure (§4.1, §4.3)**: Nút chạm $\ge 44 \times 44\text{px}$; trên mobile (`320px` – `430px`) thay bảng dữ liệu bằng Summary Cards xếp dọc; thông số kỹ thuật (`Certificate ID`, `User ID`, `Serial Number`, `Public Key PEM`) đặt gọn trong `<details>`.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

### 3.1. Sơ Đồ Kiến Trúc Phân Hệ `(admin)`

```mermaid
flowchart TD
    subgraph Web["src/web — Phân hệ (admin) & Liên kết từ (dashboard)"]
        DashNav["(dashboard)/layout.tsx\nHiện khối Quản trị nếu user.isAdmin"]
        AdminLayout["(admin)/layout.tsx\nAuth Guard + Admin Role Guard (403 view)\nAdmin Sidebar & Mobile Nav"]
        AdminStats["/admin/statistics\n4 Headline KPIs toàn sàn + Tỷ lệ tin cậy + Hạ tầng"]
        AdminCerts["/admin/certificates\nTra cứu nhanh theo GUID +\nDanh sách toàn sàn (Lọc / Tìm kiếm / Phân trang)\n+ Modal Thu hồi khẩn cấp"]
    end

    subgraph WebServices["Tầng Services (In-Memory Bearer + Single-Flight Refresh)"]
        AdminSvc["admin.service.ts\ngetSystemOverview | getAllCertificates | revokeAnyCertificate"]
        CertSvc["certificate.service.ts\ngetById (tra cứu trước khi thu hồi)"]
    end

    subgraph DotNet["src/management — 9-Project ABP Layered"]
        HttpApi["QuickSign.HttpApi\nAdminController"]
        Contracts["QuickSign.Application.Contracts\nIAdminAppService, ICurrentUserService,\nAdminCertificateListResponseDto"]
        App["QuickSign.Application\nAdminAppService, CertificateAppService"]
        Domain["QuickSign.Domain\nSystemDocumentStats, ICertificateRepository,\nISignedDocumentRepository, IApiKeyRepository"]
        Infra["QuickSign.Infrastructure\nCurrentUserService (IsAdmin)"]
        EfCore["QuickSign.EntityFrameworkCore\nEfCore*Repository (AsNoTracking + SQL Aggregate)"]
    end

    DashNav -.->|user.isAdmin| AdminLayout
    AdminLayout --> AdminStats & AdminCerts
    AdminStats --> AdminSvc
    AdminCerts --> AdminSvc & CertSvc
    AdminSvc & CertSvc --> HttpApi
    HttpApi --> Contracts --> App
    App --> Domain
    App -.-> Infra
    Domain -.-> EfCore --> PG[("PostgreSQL 17")]
```

### 3.2. Backend `.NET Management Service` (`src/management`)

| Layer (Project) | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `QuickSign.Domain` | `[NEW]` | `Documents/SystemDocumentStats.cs` | Record bất biến chứa kết quả tổng hợp SQL (`TotalSignedDocuments`, `TotalVerifications`, `UniqueVerifications`, `TamperedAlerts`) |
| `QuickSign.Domain` | `[MODIFY]` | `Repositories/ISignedDocumentRepository.cs` | Thêm `GetSystemStatsAsync(CancellationToken)` |
| `QuickSign.Domain` | `[MODIFY]` | `Repositories/ICertificateRepository.cs` | Thêm `CountAllActiveAsync`, `GetPagedListAsync(status, search, skipCount, maxResultCount)`, `GetTotalCountAsync(status, search)` |
| `QuickSign.Domain` | `[MODIFY]` | `Repositories/IApiKeyRepository.cs` | Thêm `CountAllActiveAsync(CancellationToken)` |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Repositories/EfCoreSignedDocumentRepository.cs` | Triển khai `GetSystemStatsAsync` bằng truy vấn SQL aggregate (`AsNoTracking` + `GroupBy`/`Count`/`Sum`) |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Repositories/EfCoreCertificateRepository.cs` | Triển khai `CountAllActiveAsync`, `GetPagedListAsync` (`.AsNoTracking()`, lọc `status`, tìm theo `SubjectName`/`SerialNumber`/`UserId`/`Id`), `GetTotalCountAsync` |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Repositories/EfCoreApiKeyRepository.cs` | Triển khai `CountAllActiveAsync` bằng `CountAsync(x => x.IsActive)` |
| `QuickSign.Application.Contracts` | `[MODIFY]` | `Infrastructure/ICurrentUserService.cs` | Thêm thuộc tính `bool IsAdmin { get; }` |
| `QuickSign.Application.Contracts` | `[NEW]` | `DTOs/Certificates/AdminCertificateListResponseDto.cs` | DTO phân trang gồm `Items` (`IReadOnlyList<CertificateResponseDto>`) và `TotalCount` (`int`) |
| `QuickSign.Application.Contracts` | `[MODIFY]` | `Services/IAdminAppService.cs` | Thêm `GetCertificatesAsync(CertificateStatusType? status, string? search, int skipCount, int maxResultCount, CancellationToken)` |
| `QuickSign.Infrastructure` | `[MODIFY]` | `Identity/CurrentUserService.cs` | Triển khai `IsAdmin => IsInRole("Admin") || IsInRole("sso-admin")` |
| `QuickSign.Application` | `[MODIFY]` | `Services/AdminAppService.cs` | Triển khai `GetSystemOverviewStatsAsync` thật từ 3 repositories, triển khai `GetCertificatesAsync`, cập nhật `EnsureAdmin()` dùng `_currentUserService.IsAdmin` |
| `QuickSign.Application` | `[MODIFY]` | `Services/CertificateAppService.cs` | Cập nhật kiểm tra quyền sở hữu / Admin sang `_currentUserService.IsAdmin` tại `RevokeCertificateAsync` và `GetByIdAsync` |
| `QuickSign.HttpApi` | `[MODIFY]` | `Controllers/AdminController.cs` | Bổ sung `[HttpGet("certificates")]` nhận query `status`, `search`, `skipCount = 0`, `maxResultCount = 20` |
| `QuickSign.Application.Tests` | `[NEW]` | `Admin/AdminAppServiceTests.cs` | Unit tests cho toàn bộ nghiệp vụ Admin (Happy path, Boundary pagination, Security 403, `sso-admin`) |

### 3.3. Frontend `Next.js Web Portal` (`src/web`)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Services | `[NEW]` | `src/services/admin.service.ts` | `getSystemOverview()`, `getAllCertificates(query)`, `revokeAnyCertificate(id, input)` dùng `dotnetHttpClient` |
| Feature Types & Utils | `[NEW]` | `src/features/admin/types/admin.types.ts` | Kiểu dữ liệu cho query lọc, phân trang chứng thư và thống kê quản trị |
| Feature Types & Utils | `[NEW]` | `src/features/admin/utils/admin-certificate-query.ts` | Helper xây dựng query string an toàn, validate định dạng GUID cho tra cứu khẩn cấp, tính toán tỷ lệ xác thực / cảnh báo (tránh chia cho 0) |
| Feature Components | `[NEW]` | `src/features/admin/components/admin-statistics-view.tsx` | Trang thống kê toàn nền tảng F-Pattern: 4 Headline KPIs, phân tích độ tin cậy xác thực, tài nguyên đang hoạt động, nút làm mới & dấu thời gian |
| Feature Components | `[NEW]` | `src/features/admin/components/admin-certificates-manager.tsx` | Tra cứu khẩn cấp theo GUID, thanh lọc trạng thái & tìm kiếm, bảng desktop / thẻ tóm tắt mobile, phân trang, modal thu hồi khẩn cấp kèm nhắc nhở LTV |
| App Router | `[MODIFY]` | `src/app/(dashboard)/layout.tsx` | Bổ sung mục điều hướng sang Quản trị (`/admin/statistics`, `/admin/certificates`) khi `user.isAdmin === true` |
| App Router | `[NEW]` | `src/app/(admin)/layout.tsx` | Khung điều hướng riêng của Admin với Auth Guard + Role Guard (`403 Access Denied` view cho non-admin), nút quay lại `/overview`, đổi ngôn ngữ & đăng xuất |
| App Router | `[NEW]` | `src/app/(admin)/admin/statistics/page.tsx` | Route trang Thống kê toàn nền tảng |
| App Router | `[NEW]` | `src/app/(admin)/admin/certificates/page.tsx` | Route trang Quản trị & Thu hồi khẩn cấp chứng thư |
| i18n (`vi` & `en`) | `[NEW]` | `src/locales/vi/admin.json`, `src/locales/en/admin.json` | 100% văn bản giao diện quản trị tiếng Việt & tiếng Anh tự nhiên |
| i18n (`vi` & `en`) | `[MODIFY]` | `src/i18n/types.ts`, `src/i18n/language-context.tsx` | Đăng ký namespace `admin` đảm bảo type-safe tuyệt đối giữa `vi` và `en` |
| Styles Tập Trung | `[MODIFY]` | `src/styles/ui.styles.ts` | Thêm preset cho Admin badge, Admin active nav item và bộ nút lọc (filter pills) |
| Unit Tests | `[NEW]` | `tests/admin-certificate-query.test.ts`, `tests/admin-service.test.ts` | Vitest kiểm thử query builder, UUID guard, tỷ lệ thống kê, và ánh xạ endpoint của `adminService` |

### 3.4. Tài Liệu (`docs/`)
* `[MODIFY]` `docs/quicksign_api_specification.md`: Bổ sung mục 7.3 đặc tả endpoint `GET /api/v1/admin/certificates`.

---

## 4. Error Codes Impact
* **Không thêm mã lỗi backend mới** — tái sử dụng hoàn toàn các mã lỗi `SCREAMING_SNAKE_CASE` đã đăng ký trong `docs/error_codes.md` và `src/web/src/locales/{vi,en}/errors.json`:
  - `UNAUTHORIZED` (`401`): Phiên không hợp lệ hoặc chưa đăng nhập.
  - `FORBIDDEN_ACCESS` (`403`): Tài khoản không có quyền Quản trị viên (`Admin` / `admin` / `sso-admin`).
  - `CERT_NOT_FOUND` (`404`): Không tìm thấy chứng thư theo GUID chỉ định.
  - `CERT_ALREADY_REVOKED` (`400`): Chứng thư đã bị thu hồi trước đó.
  - `INVALID_REVOCATION_TIMESTAMP` (`400`): Mốc thời gian `invalidatedFrom` sớm hơn thời điểm tạo chứng thư.
  - `INVALID_PAYLOAD` (`400`): Tham số truy vấn hoặc nội dung yêu cầu không hợp lệ.

---

## 5. Performance & Background Offloading
* **Truy vấn SQL tổng hợp trực tiếp (`src/management`)**:
  - `EfCoreSignedDocumentRepository.GetSystemStatsAsync` thực hiện tổng hợp `COUNT` / `SUM` ngay trong PostgreSQL (`AsNoTracking()`), **tuyệt đối không** gọi `.ToListAsync()` tải toàn bộ bảng tài liệu vào RAM .NET.
  - `EfCoreCertificateRepository.GetPagedListAsync` dùng `.AsNoTracking()`, giới hạn cứng `maxResultCount <= 100` để ngăn truy vấn quá lớn.
* **Tối ưu phản hồi Cache khi thu hồi khẩn cấp**:
  - `AdminAppService.RevokeAnyCertificateAsync` tái sử dụng `CertificateAppService.RevokeCertificateAsync`, đảm bảo xóa ngay khóa `cert:{certificateId}` trên Redis ngay sau khi commit PostgreSQL để Go Crypto Engine ngừng chấp nhận ký mới tức thì.
* **Tải song song & tối ưu UI (`src/web`)**:
  - `admin/certificates` không gửi request rác khi người dùng đang gõ (chỉ truy vấn khi submit tìm kiếm hoặc đổi bộ lọc/trang); hỗ trợ hủy request cũ bằng `AbortController` khi chuyển bộ lọc nhanh.
* **Background Offloading**: Không phát sinh thêm tác vụ nền mới (tổng hợp hệ thống chạy trên chỉ mục hiện có và chỉ phục vụ nhóm nhỏ quản trị viên).

---

## 6. Execution Checklist

- [ ] **Bước 0:** Sau khi kế hoạch được duyệt, cập nhật trạng thái file plan tại `docs/plans/active/2026-11-23-web-phase3-step4-admin.md` từ `DRAFT` $\rightarrow$ `APPROVED` $\rightarrow$ `IN_PROGRESS`.
- [ ] **Bước 1 (`.NET` Domain & EF Core):** Tạo `SystemDocumentStats`, mở rộng `ISignedDocumentRepository`, `ICertificateRepository`, `IApiKeyRepository` và triển khai trong `EfCore*Repository` với `.AsNoTracking()` & SQL Aggregate.
- [ ] **Bước 2 (`.NET` Identity, Application & HttpApi):** Thêm `IsAdmin` vào `ICurrentUserService`/`CurrentUserService`, tạo `AdminCertificateListResponseDto`, hoàn thiện `AdminAppService`, đồng bộ `CertificateAppService` và thêm `[HttpGet("certificates")]` vào `AdminController`.
- [ ] **Bước 3 (`.NET` Tests & Build):** Viết `AdminAppServiceTests` và chạy `dotnet build -c Release` (0 warnings/errors) & `dotnet test`.
- [ ] **Bước 4 (`Next.js` Services, i18n & Styles):** Tạo `admin.types.ts`, `admin-certificate-query.ts`, `admin.service.ts`, `locales/{vi,en}/admin.json`, cập nhật `i18n/types.ts`, `language-context.tsx` và `ui.styles.ts`.
- [ ] **Bước 5 (`Next.js` Layouts & Admin Guard):** Cập nhật `(dashboard)/layout.tsx` (hiện khối Quản trị cho `user.isAdmin`) và tạo `(admin)/layout.tsx` với Auth + Role Guard (`403` view).
- [ ] **Bước 6 (`Next.js` Admin Pages):** Triển khai `AdminStatisticsView` + `/admin/statistics` và `AdminCertificatesManager` + `/admin/certificates`.
- [ ] **Bước 7 (`Next.js` Unit Tests & Docs):** Viết Vitest (`admin-certificate-query.test.ts`, `admin-service.test.ts`) và cập nhật `docs/quicksign_api_specification.md`.
- [ ] **Bước 8 (Pre-Handover Verification):** Chạy đầy đủ kiểm thử `.NET` (`dotnet build -c Release`, `dotnet test`) và `Next.js` (`npm run lint`, `npm run typecheck`, `npm run test`, `npm run build`), kiểm tra sạch dead code & English comments, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/`, và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | Admin gọi `GET /api/v1/admin/stats/overview` | `.NET` | Trả về đúng số liệu tổng hợp thật từ PostgreSQL (không còn DTO toàn `0`) |
| **Happy Path** | Admin gọi `GET /api/v1/admin/certificates?status=1&search=ABC&skipCount=0&maxResultCount=20` | `.NET` | Trả về `Items` khớp bộ lọc + `TotalCount` chính xác |
| **Happy Path** | Tài khoản có role `sso-admin` gọi thống kê, xem danh sách và thu hồi chứng thư | `.NET` & `Web` | Được phép truy cập đồng bộ ở cả Controller, Application Service và Frontend Guard |
| **Happy Path** | Admin mở `/admin/statistics` và bấm **Làm mới** | `Web` | Hiển thị 4 Headline KPIs, tỷ lệ xác thực/cảnh báo, hạ tầng đang bật và cập nhật giờ làm mới |
| **Happy Path** | Admin lọc/tìm kiếm và thu hồi 1 chứng thư `Active` tại `/admin/certificates` | `Web` | Gọi `PUT /admin/certificates/{id}/revoke`, hiển thị thông báo thành công và cập nhật trạng thái sang `Đã thu hồi` |
| **Happy Path** | Admin nhập GUID vào ô tra cứu khẩn cấp | `Web` | Tải trước chi tiết qua `GET /certificates/{id}` và mở hộp thoại thu hồi chính xác chứng thư đó |
| **Edge / Boundary** | Truyền `skipCount = -5`, `maxResultCount = 500` vào `GET /api/v1/admin/certificates` | `.NET` | Tự chuẩn hóa về `skipCount = 0`, `maxResultCount = 100` |
| **Edge / Boundary** | Hệ thống chưa có tài liệu hoặc lượt kiểm tra (`totalVerifications = 0`) | `.NET` & `Web` | Trả `0` an toàn, không lỗi `NaN` hay chia cho `0` khi tính tỷ lệ |
| **Edge / Boundary** | Nhập chuỗi không phải GUID vào ô tra cứu nhanh | `Web` | Báo lỗi validation thân thiện tại client, không gửi request thừa |
| **Edge / Boundary** | Kiểm tra giao diện Admin trên viewport mobile (`375px`) | `Web` | Bảng chứng thư tự chuyển sang Summary Cards xếp dọc, nút bấm $\ge 44 \times 44\text{px}$, không tràn ngang |
| **Security / Failure** | User thường gọi trực tiếp các endpoint `/api/v1/admin/*` | `.NET` | Trả `403 FORBIDDEN_ACCESS` (cả ở `[Authorize]` lẫn `AdminAppService.EnsureAdmin()`) |
| **Security / Failure** | User thường truy cập URL `/admin/statistics` hoặc `/admin/certificates` | `Web` | `(admin)/layout.tsx` không gọi API admin, hiển thị màn hình từ chối quyền `403` kèm nút về `/overview` |
| **Security / Failure** | Người chưa đăng nhập truy cập `/admin/statistics` | `Web` | Chuyển hướng về `/login` |
| **Security / Failure** | Admin thu hồi chứng thư đã thu hồi trước đó hoặc chọn `invalidatedFrom` trước `createdAt` | `.NET` & `Web` | Trả `CERT_ALREADY_REVOKED` / `INVALID_REVOCATION_TIMESTAMP` và dịch tự nhiên theo `vi`/`en` |
