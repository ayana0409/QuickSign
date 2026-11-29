# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-10: BẢO MẬT TLS OIDC, GIỚI HẠN SWAGGER PRODUCTION, SỬA `CurrentUserService` & ĐỒNG NHẤT QUYỀN `sso-admin` (.NET MANAGEMENT SERVICE)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-10-DOTNET-TLS-SWAGGER-AUTH`
* **File Kế Hoạch:** `docs/plans/archived/2026-11-28-fix-10-dotnet-tls-swagger-and-auth-hardening.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành, kiểm thử .NET PASS 100% và lưu trữ)*
* **Mức Độ Ưu Tiên:** `CRITICAL` (Chống MITM OIDC JWKS, khóa Swagger/lộ thông tin ở Production và vá lỗi phân quyền)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — `QuickSign.Domain.Shared/AuthorizationPolicies.cs`, `QuickSign.HttpApi.Host/Configuration/HostConfigurationExtensions.cs`, `Program.cs`, `QuickSign.Infrastructure/Identity/CurrentUserService.cs`, `QuickSign.HttpApi/Controllers/AdminController.cs`, và unit tests.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Tắt xác thực TLS cho OIDC & mở Swagger công khai ở Production (`HostConfigurationExtensions.cs`):**
   * `JwtBearer` trước đây hardcode `RequireHttpsMetadata = false` và `DangerousAcceptAnyServerCertificateValidator` ở mọi môi trường; `UseSwaggerDocumentation()` chạy cả ở Production; `OnChallenge` trả thẳng `AuthenticateFailure.Message` & thông điệp Swagger.
   * **Giải pháp:**
     - Truyền `IHostEnvironment` vào `AddHostServices(configuration, environment)` / `ConfigureJwtAuthentication(...)`.
     - Mặc định bật xác thực TLS (`RequireHttpsMetadata = true`, không gắn `DangerousAcceptAnyServerCertificateValidator`). Chỉ bỏ qua TLS khi `environment.IsDevelopment() && SsoIdentity:AllowInsecureTls == true`.
     - Chỉ gọi `app.UseSwaggerDocumentation()` khi `app.Environment.IsDevelopment()`.
     - Trong `OnChallenge`, ghi log qua `ILogger`, trả payload chuẩn ADR 0001 (chỉ kèm `message` debug khi `IsDevelopment()`).
2. **Lỗi toán tử `bool?` trong `CurrentUserService.UserId`:**
   * Đổi `!user.Identity?.IsAuthenticated == true` $\rightarrow$ `user.Identity?.IsAuthenticated != true`.
3. **Không đồng nhất quyền `sso-admin` trên `AdminController`:**
   * Tạo hằng số `AuthorizationPolicies.AdminOnly` trong `QuickSign.Domain.Shared` và đăng ký policy `"AdminOnly"` trong `HostConfigurationExtensions.cs` (khớp `"Admin"` và `"sso-admin"` không phân biệt hoa/thường, hỗ trợ chuỗi phẩy); gắn `[Authorize(Policy = AuthorizationPolicies.AdminOnly)]` lên `AdminController`.

---

## 3. Execution Checklist
- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Host Security):** Cập nhật `Program.cs` và `HostConfigurationExtensions.cs` (TLS OIDC mặc định an toàn, Swagger chỉ bật ở Development, `OnChallenge` không lộ chi tiết nội bộ, đăng ký policy `"AdminOnly"`).
- [x] **Bước 2 (Identity & AuthZ):** Sửa `CurrentUserService.UserId` và `AdminController`.
- [x] **Bước 3 (Testing):** Viết unit tests tại `CurrentUserServiceTests.cs`; chạy `dotnet build -c Release -m:1 --no-restore` (`0 Error(s)`) & `dotnet test` (**93/93 PASS**).
- [x] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.
