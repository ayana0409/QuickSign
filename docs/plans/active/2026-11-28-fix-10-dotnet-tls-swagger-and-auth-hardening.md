# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-10: BẢO MẬT TLS OIDC, GIỚI HẠN SWAGGER PRODUCTION, SỬA `CurrentUserService` & ĐỒNG NHẤT QUYỀN `sso-admin` (.NET MANAGEMENT SERVICE)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-10-DOTNET-TLS-SWAGGER-AUTH`
* **File Kế Hoạch:** `docs/plans/active/2026-11-28-fix-10-dotnet-tls-swagger-and-auth-hardening.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa chỉnh sửa mã nguồn)*
* **Mức Độ Ưu Tiên:** `CRITICAL` (Chống MITM OIDC JWKS, khóa Swagger/lộ thông tin ở Production và vá lỗi phân quyền)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — `QuickSign.HttpApi.Host/Configuration/HostConfigurationExtensions.cs`, `Program.cs`, `QuickSign.Infrastructure/Identity/CurrentUserService.cs`, `QuickSign.Application/Services/DocumentAppService.cs`, `QuickSign.HttpApi/Controllers/AdminController.cs`, và unit tests.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Tắt xác thực TLS cho OIDC & mở Swagger công khai ở Production (`HostConfigurationExtensions.cs`):**
   * `JwtBearer` đang hardcode `RequireHttpsMetadata = false` và `DangerousAcceptAnyServerCertificateValidator` ở mọi môi trường.
   * `UseSwaggerDocumentation()` (kèm redirect `/` $\rightarrow$ `/swagger`) chạy ở cả Production; `OnChallenge` trả thẳng `context.AuthenticateFailure.Message` và hướng dẫn bấm nút Authorize của Swagger.
   * **Giải pháp:**
     - Truyền `IHostEnvironment` vào `AddHostServices(configuration, environment)` / `ConfigureJwtAuthentication(...)`.
     - Mặc định luôn bật xác thực TLS (`RequireHttpsMetadata = true`, không gắn `DangerousAcceptAnyServerCertificateValidator`). Chỉ cho phép bỏ qua xác thực chứng chỉ khi `environment.IsDevelopment()` **và** cấu hình `SsoIdentity:AllowInsecureTls == true`.
     - Trong `UseHostPipeline()`, chỉ gọi `app.UseSwaggerDocumentation()` khi `app.Environment.IsDevelopment()`.
     - Trong `OnChallenge`, ghi log chi tiết `context.AuthenticateFailure` qua `ILogger`, nhưng **chỉ trả payload chuẩn ADR 0001** (`errorCode: UNAUTHORIZED`, `httpStatus: 401`, `timestamp`, `traceId`) không kèm chuỗi lỗi nội bộ hay thông điệp Swagger trên Production (có thể giữ thông báo debug nhẹ chỉ khi `IsDevelopment()`).
2. **Lỗi toán tử `bool?` trong `CurrentUserService.UserId`:**
   * Dòng `if (user == null || !user.Identity?.IsAuthenticated == true)` đánh giá `!null == true` thành `false` khi `user.Identity == null`.
   * **Giải pháp:** Đổi sang `if (user == null || user.Identity?.IsAuthenticated != true)` đồng nhất với `UserName` và `Email`.
3. **Không đồng nhất quyền `sso-admin`:**
   * `ApiKeyAppService.cs` đã dùng `_currentUserService.IsAdmin`, nhưng `DocumentAppService.cs` (`GetByIdAsync`, `GetVerificationHistoryAsync`) vẫn kiểm tra cứng `_currentUserService.IsInRole("Admin")` khiến `sso-admin` bị `403`.
   * Ngoài ra, `[Authorize(Roles = "Admin,admin,sso-admin")]` trên `AdminController` dùng `ClaimsPrincipal.IsInRole` mặc định (phân biệt hoa/thường và không tách claim chứa dấu phẩy).
   * **Giải pháp:**
     - Đổi `DocumentAppService.cs` dòng 55 & 90 sang `!_currentUserService.IsAdmin`.
     - Đăng ký Authorization Policy `"AdminOnly"` trong `HostConfigurationExtensions.cs` sử dụng logic khớp role không phân biệt hoa thường & hỗ trợ chuỗi phẩy (nhất quán với `CurrentUserService.IsAdmin`) và gắn `[Authorize(Policy = "AdminOnly")]` lên `AdminController`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Host Configuration | `[MODIFY]` | `src/management/src/QuickSign.HttpApi.Host/Program.cs`, `Configuration/HostConfigurationExtensions.cs` | Truyền `IHostEnvironment`; bật TLS mặc định cho JwtBearer (chỉ allow insecure khi Development + config flag); chỉ bật Swagger khi `IsDevelopment()`; làm sạch response `OnChallenge`; thêm policy `"AdminOnly"` |
| Current User Service | `[MODIFY]` | `src/management/src/QuickSign.Infrastructure/Identity/CurrentUserService.cs` | Sửa `!user.Identity?.IsAuthenticated == true` $\rightarrow$ `user.Identity?.IsAuthenticated != true` |
| Document AppService | `[MODIFY]` | `src/management/src/QuickSign.Application/Services/DocumentAppService.cs` | Đổi `_currentUserService.IsInRole("Admin")` $\rightarrow$ `_currentUserService.IsAdmin` tại `GetByIdAsync` và `GetVerificationHistoryAsync` |
| Admin Controller | `[MODIFY]` | `src/management/src/QuickSign.HttpApi/Controllers/AdminController.cs` | Dùng `[Authorize(Policy = "AdminOnly")]` đồng bộ với `CurrentUserService.IsAdmin` |
| Unit Tests | `[NEW]` / `[MODIFY]` | `QuickSign.Infrastructure.Tests/Identity/CurrentUserServiceTests.cs`, `QuickSign.Application.Tests/Documents/DocumentAppServiceTests.cs` | Test `CurrentUserService.UserId` khi `Identity == null`, test `sso-admin` truy cập `DocumentAppService` và policy `"AdminOnly"` |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Giữ nguyên `UNAUTHORIZED` (401) và `FORBIDDEN_ACCESS` (403) theo `docs/error_codes.md`.

---

## 5. Performance & Background Offloading
* Không ảnh hưởng hiệu năng; loại bỏ việc khởi tạo `HttpClientHandler` tùy chỉnh không an toàn ở môi trường Production.

---

## 6. Execution Checklist
- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (Host Security):** Cập nhật `Program.cs` và `HostConfigurationExtensions.cs` (TLS OIDC mặc định an toàn, Swagger chỉ bật ở Development, `OnChallenge` không lộ chi tiết nội bộ, đăng ký policy `"AdminOnly"`).
- [ ] **Bước 2 (Identity & AuthZ):** Sửa `CurrentUserService.UserId`, `DocumentAppService`, và `AdminController`.
- [ ] **Bước 3 (Testing):** Viết unit tests cho `CurrentUserService` và `DocumentAppService`; chạy `dotnet build --configuration Release` và `dotnet test`.
- [ ] **Bước 4 (Handover):** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Người dùng có role `sso-admin` gọi `DocumentAppService.GetByIdAsync` và `GetVerificationHistoryAsync` cho tài liệu user khác | Được phép truy cập, trả về DTO hợp lệ |
| **Edge / Boundary** | `ClaimsPrincipal` có `Identity == null` gọi `CurrentUserService.UserId` | Trả về `null` ngay lập tức (không đi tiếp xuống `FindFirst`) |
| **Edge / Boundary** | JWT có role dạng chuỗi gộp `"user,sso-admin"` hoặc `"SSO-ADMIN"` gọi endpoint trên `AdminController` | Policy `"AdminOnly"` nhận diện đúng và cho phép |
| **Security / Failure** | Chạy host với `ASPNETCORE_ENVIRONMENT=Production` | `/swagger` trả `404`; `JwtBearerOptions.RequireHttpsMetadata == true`; `BackchannelHttpHandler` không tắt TLS verification; 401 `OnChallenge` không lộ `AuthenticateFailure.Message` hay chuỗi Swagger |
