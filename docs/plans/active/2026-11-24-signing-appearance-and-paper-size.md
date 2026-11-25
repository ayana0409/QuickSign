# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## THIẾT KẾ VỊ TRÍ KÝ & KHỔ GIẤY PDF (`SigningAppearanceConfig`)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-24-SIGNING-APPEARANCE-PAPER-SIZE`
* **File Kế Hoạch:** `docs/plans/active/2026-11-24-signing-appearance-and-paper-size.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa viết code ứng dụng)*
* **Điều Kiện Tiên Quyết:** Đã hoàn tất `docs/plans/archived/2026-11-24-default-certificate-selection.md`. Cần vượt qua **Bước 3a (POC tương thích thư viện PDF)** trước khi mở rộng toàn bộ UI.
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/management/` — Bổ sung 4 Enums (`PaperSizeType`, `SigningAppearanceMode`, `MarginEdgeType`, `SigningPageScopeType`), Value Object `SigningAppearance`, cột `certificates.signing_appearance` (`jsonb`) + EF Core Migration `AddCertificateSigningAppearance`, kế thừa `SigningAppearance` khi xoay vòng chứng thư mặc định (`RotateDefaultCertificateAsync`), FluentValidation (đồng thời fix `ValidityDays` khi `NeverExpires = true`), và API `PUT /api/v1/certificates/{id}/appearance`.
  - `src/crypto-engine/` — Định nghĩa `SigningAppearanceConfig`, đọc `signing_appearance` từ PostgreSQL, nhận form field override `appearance` trên `POST /api/v1/sign/pdf`, nâng cấp `PadesPdfAdapter` theo quy trình **2-Stage Pre-Sign Visual Stamping + URI Link Annotation $\rightarrow$ PAdES-BES Signing** (có nhúng font TTF tiếng Việt nếu được xác nhận), bảo toàn hoàn toàn `/ByteRange`.
  - `src/web/` — Xây dựng `appearance-geometry.ts` và component tái sử dụng `SigningAppearanceEditor` (preview tờ giấy tương tác bằng Pointer Events không cần thêm npm package nặng + 2 tab Tọa độ / Mép giấy 4 hướng), tích hợp vào `certificates-manager.tsx` (tạo mới & nút **Vị trí ký**) và `signing-studio.tsx` (override cho riêng từng file), bổ sung i18n `vi`/`en` và Vitest.
  - `docs/` — Cập nhật `docs/quicksign_api_specification.md` và `docs/error_codes.md`.

---

## 2. Mục Tiêu & Thiết Kế Cấu Hình (`SigningAppearanceConfig`)

Cung cấp cấu hình hiển thị chữ ký số linh hoạt cho PDF gồm **2 chế độ** — (1) **Tọa độ trên trang cuối (`COORDINATE`)** và (2) **Dải/khung bám 4 mép giấy (`MARGIN`)** — kết hợp **khổ giấy tham chiếu (`paperSize`)**, lưu trong PostgreSQL theo từng chứng thư, tự động kế thừa khi xoay vòng chứng thư mặc định (`Rotate`), cho phép chỉnh sửa (`Edit`), ghi đè theo từng request ký, và nhúng liên kết xác minh bấm được (`URI Link Annotation`) nằm trọn trong `/ByteRange` của chữ ký PAdES.

### 2.1. JSON Schema chuẩn (Lưu trong cột `certificates.signing_appearance` kiểu `JSONB`)
*(Quy ước nhất quán giữa `.NET` `JsonStringEnumConverter(JsonNamingPolicy.SnakeCaseUpper)`, PostgreSQL `jsonb`, `Go` `encoding/json`, và `Next.js` TypeScript: property `camelCase`, enum `SCREAMING_SNAKE_CASE`.)*

```json
{
  "paperSize": "A4_PORTRAIT",
  "customPaper": {
    "widthPt": 595,
    "heightPt": 842
  },
  "mode": "COORDINATE",
  "coordinate": {
    "pageTarget": "LAST",
    "xRatio": 0.60,
    "yRatio": 0.05,
    "widthPt": 200,
    "heightPt": 60
  },
  "margin": {
    "edge": "BOTTOM",
    "offsetPt": 14,
    "pageScope": "ALL_PAGES",
    "showQr": false
  },
  "includeVerifyLink": true
}
```

### 2.2. Quy Ước Nghiệp Vụ & Kiến Trúc Kỹ Thuật (Đã Kiểm Chứng Codebase)
1. **Vai trò của Khổ giấy (`paperSize`):**
   * `AUTO` | `A4_PORTRAIT` ($595 \times 842\text{ pt}$) | `A4_LANDSCAPE` ($842 \times 595\text{ pt}$) | `LETTER` ($612 \times 792\text{ pt}$) | `CUSTOM` ($100 \le w, h \le 3000\text{ pt}$).
   * `paperSize` dùng để dựng **khung xem trước đúng tỷ lệ trên UI** và làm fallback nếu trang PDF thiếu box. Khi ký thật, Go Crypto Engine luôn đọc kích thước trang thực tế (`CropBox` / `MediaBox` có xét `/Rotate`) của từng trang PDF và ánh xạ theo tỷ lệ chuẩn hóa `xRatio`/`yRatio` — **không cắt hay biến đổi khổ giấy gốc của PDF**.
2. **Chiến lược 2-Stage giữa `COORDINATE` và `MARGIN` (tránh vẽ đè 2 khung chữ ký):**
   * **Chế độ `COORDINATE` (Trang cuối `LAST`):**
     * Đọc số trang thực tế $N$ và kích thước trang $N$ (`CropBox`/`MediaBox` + `/Rotate`).
     * Tính tọa độ $(x, y)$ từ `xRatio`, `yRatio` $\in [0, 1]$ (gốc $(0, 0)$ ở góc dưới-trái chuẩn PDF), `widthPt` $\in [80, 500]$, `heightPt` $\in [24, 300]$, và clamp an toàn sao cho khung không tràn khỏi trang.
     * Stage 1: Nếu `includeVerifyLink = true`, chèn URI Link Annotation trỏ tới `{webPortalURL}/verify/{docCode}` (vị trí không bị widget chữ ký chặn click — kiểm chứng thực tế tại Bước 3a).
     * Stage 2: Dùng `digitorus/pdfsign` (`signBuilder.Page(N).Appearance(app, x, y)`) vẽ khung chữ ký (QR + Người ký + Thời gian UTC + Mã tài liệu) và ký PAdES-BES.
   * **Chế độ `MARGIN` (Dải bám 4 mép giấy: `TOP` / `BOTTOM` / `LEFT` / `RIGHT`):**
     * `offsetPt` $\in [8, 120]\text{ pt}$ (mặc định `14pt`), `pageScope`: `ALL_PAGES` hoặc `LAST_PAGE`, `showQr`: mặc định `false`.
     * Stage 1: Vẽ dải thông tin xác thực bám cạnh (ngang $0^\circ$ cho `TOP`/`BOTTOM`, xoay dọc $90^\circ$ cho `LEFT`/`RIGHT`, kèm QR thu gọn nếu `showQr = true`) lên phạm vi trang đã chọn và gắn URI Link Annotation phủ đúng vùng dải chữ (bấm mở `/verify/{docCode}`).
     * Stage 2: Dùng `digitorus/pdfsign` ký PAdES-BES dạng **invisible signature** trên trang cuối (`signBuilder.Page(N)` không gọi `Appearance(...)`) để không vẽ thừa thêm 1 khung ở góc dưới phải — toàn bộ dải chữ & URI Link từ Stage 1 đều nằm gọn trong `/ByteRange` của chữ ký số!
3. **Tính bất biến & kế thừa:**
   * Chỉnh sửa `signing_appearance` chỉ áp dụng cho các lần ký PDF mới; không tác động tới hash hay tệp của bất kỳ `signed_documents` nào đã phát hành.
   * Khi gọi `RotateDefaultCertificateAsync`, chứng thư mặc định mới **tự động kế thừa `SigningAppearance`** của chứng thư cũ.
4. **Font tiếng Việt (Unicode):**
   * `digitorus/pdfsign` hỗ trợ `doc.UseFont(name, ttfBytes)` và `pdfcpu` hỗ trợ cài đặt/nhúng TrueType font (TTF). Cần xác nhận phương án nhúng font TTF tiếng Việt nhẹ qua `//go:embed` ngay tại Bước 3a.

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

### 3.1. Backend `.NET Management Service` (`src/management`)

| Layer (Project) | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| `QuickSign.Domain.Shared` | `[NEW]` | `Certificates/PaperSizeType.cs`, `SigningAppearanceMode.cs`, `MarginEdgeType.cs`, `SigningPageScopeType.cs` | 4 enum chuẩn nghiệp vụ cho cấu hình hiển thị chữ ký |
| `QuickSign.Domain.Shared` | `[MODIFY]` | `QuickSignDomainErrorCodes.cs` | Đăng ký `INVALID_SIGNING_APPEARANCE` |
| `QuickSign.Domain` | `[NEW]` | `Certificates/SigningAppearance.cs` | Value Object kế thừa `SeedWork.ValueObject`, gồm `CustomPaperDimensions`, `CoordinatePlacement`, `MarginPlacement`, factory `CreateDefault()` và kiểm tra invariants |
| `QuickSign.Domain` | `[MODIFY]` | `Certificates/Certificate.cs`, `Certificates/ICertificateManager.cs`, `Certificates/CertificateManager.cs` | Thêm `SigningAppearance`, khởi tạo mặc định trong constructor, thêm `UpdateSigningAppearance(...)` (chặn nếu `Status != Active` hoặc đã hết hạn khi `!NeverExpires`) |
| `QuickSign.EntityFrameworkCore` | `[MODIFY]` | `Configurations/CertificateConfiguration.cs` | Map cột `signing_appearance` (`jsonb`) bằng `System.Text.Json` (`camelCase` + `JsonStringEnumConverter(JsonNamingPolicy.SnakeCaseUpper)`) + `ValueComparer<SigningAppearance>` |
| `QuickSign.EntityFrameworkCore` | `[NEW]` | `Migrations/<Timestamp>_AddCertificateSigningAppearance.cs` | Migration thêm cột `signing_appearance` (`jsonb`, nullable để tương thích ngược bản ghi cũ) |
| `QuickSign.Application.Contracts` | `[NEW]` / `[MODIFY]` | `DTOs/Certificates/SigningAppearanceDto.cs`, `UpdateCertificateAppearanceRequestDto.cs`, `IssueCertificateRequestDto.cs`, `CertificateResponseDto.cs`, `Services/ICertificateAppService.cs` | DTO cấu hình & request cập nhật; thêm `UpdateAppearanceAsync(Guid certificateId, UpdateCertificateAppearanceRequestDto request, CancellationToken)` |
| `QuickSign.Application` | `[NEW]` / `[MODIFY]` | `Validators/SigningAppearanceDtoValidator.cs`, `UpdateCertificateAppearanceRequestValidator.cs`, `IssueCertificateRequestValidator.cs`, `Services/CertificateAppService.cs`, `Mappings/QuickSignApplicationAutoMapperProfile.cs` | FluentValidation kiểm tra chéo theo `Mode`/`PaperSize` (cũng bổ sung `.When(x => !x.NeverExpires)` cho `ValidityDays`); cập nhật `IssueCertificateAsync`, kế thừa `SigningAppearance` trong `RotateDefaultCertificateAsync`, triển khai `UpdateAppearanceAsync` (kiểm tra ownership, lưu DB, xóa cache Redis `cert:{id}`) |
| `QuickSign.HttpApi` | `[MODIFY]` | `Controllers/CertificatesController.cs` | Expose `PUT /api/v1/certificates/{id:guid}/appearance` |
| Tests (`.NET`) | `[MODIFY]` | `QuickSign.Domain.Tests/Certificates/CertificateTests.cs`, `QuickSign.Application.Tests/Certificates/CertificateAppServiceTests.cs` | Test invariants `SigningAppearance`, `UpdateSigningAppearance` (chặn `REVOKED`), kế thừa khi `Rotate`, và ownership `403` |

### 3.2. Backend `Go Crypto Engine` (`src/crypto-engine`)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Dependency & Assets | `[MODIFY]` / `[NEW]` | `go.mod`, `go.sum`, `internal/adapters/outbound/pdf_pades/assets/` (font TTF nếu xác nhận) | Bổ sung `github.com/pdfcpu/pdfcpu` (sau khi kiểm chứng POC ở Bước 3a) và font TTF tiếng Việt nhúng qua `//go:embed` |
| Domain | `[MODIFY]` | `internal/core/domain/signing.go`, `internal/core/domain/verification.go` | Thêm `SigningAppearanceConfig` (+ `DefaultSigningAppearance()`, `Validate()`), gắn `Appearance *SigningAppearanceConfig` vào `SignPdfInput` và `CertificateEntity` |
| Outbound Port | `[MODIFY]` | `internal/core/ports/outbound.go` | Mở rộng `PdfCryptoPort.SignPdfPades(...)` nhận `appearance domain.SigningAppearanceConfig` |
| Postgres Adapter | `[MODIFY]` | `internal/adapters/outbound/postgres/pgx_repository.go` | Đọc thêm cột `signing_appearance` (`[]byte` JSONB) trong `GetActiveCertificate`; fallback `DefaultSigningAppearance()` nếu `NULL` |
| HTTP Handler & Service | `[MODIFY]` | `internal/adapters/inbound/http/sign_handler.go`, `internal/core/services/signing_service.go` | Parse form field tùy chọn `appearance` (lỗi trả `400 INVALID_SIGNING_APPEARANCE`), merge theo thứ tự `Request.Appearance > Cert.SigningAppearance > DefaultSigningAppearance()` |
| PDF PAdES Adapter | `[NEW]` / `[MODIFY]` | `internal/adapters/outbound/pdf_pades/stamper.go`, `pades_adapter.go` | **Stage 1 (Pre-Sign Stamping):** đọc `CropBox`/`MediaBox` & `/Rotate`, tính tọa độ + clamp an toàn, vẽ dải 4 cạnh (`MARGIN`) + QR tùy chọn, chèn Link Annotation (`/Subtype /Link`, `/S /URI`). **Stage 2 (PAdES Signing):** ký PKCS#7/CMS trên PDF sau Stage 1 bằng `digitorus/pdfsign` (`signBuilder.Page(lastPage)` — vẽ widget cho `COORDINATE`, invisible cho `MARGIN`) |
| Tests (`Go`) | `[MODIFY]` | `internal/adapters/outbound/pdf_pades/pades_adapter_test.go`, `tests/unit/signing_service_test.go` | Test PDF 1 trang & nhiều trang (dọc/ngang), 4 hướng `MARGIN` (`ALL_PAGES`/`LAST_PAGE`), `COORDINATE` clamping, tamper test sửa 1 byte URI link phải trả `TAMPERED_CONTENT` |

### 3.3. Frontend `Next.js Web Portal` (`src/web`)

| Khu Vực | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Types & Services | `[MODIFY]` | `src/features/certificates/types/certificate.types.ts`, `src/features/signing/types/signing.types.ts`, `src/services/certificate.service.ts`, `src/services/crypto.service.ts` | Bổ sung types `SigningAppearanceConfig`, hàm `updateCertificateAppearance(id, payload)`, mở rộng `signPdf` gửi tùy chọn `appearance` JSON trong `FormData` |
| UI Utils & Editor | `[NEW]` | `src/features/certificates/utils/appearance-geometry.ts`, `src/features/certificates/components/signing-appearance-editor.tsx` | Quy đổi tọa độ preview $\leftrightarrow$ `xRatio`/`yRatio` + clamping; UI chọn khổ giấy mẫu, 2 tab (`Tọa độ trang cuối` với canvas kéo-thả/bấm Pointer Events + preset nhanh, `Mép giấy 4 hướng` + `offsetPt` + `pageScope` + `showQr`), toggle `includeVerifyLink` |
| Pages Integration | `[MODIFY]` | `src/features/certificates/components/certificates-manager.tsx`, `src/features/signing/components/signing-studio.tsx` | Tích hợp vào modal tạo chứng thư, thêm nút **Vị trí ký** (Modal Edit) & tóm tắt cấu hình trên từng thẻ chứng thư `ACTIVE`; thêm công tắc **Tùy chỉnh vị trí cho riêng tệp này** trên `/sign` |
| i18n & Unit Tests | `[MODIFY]` / `[NEW]` | `src/locales/{vi,en}/dashboard.json`, `src/locales/{vi,en}/errors.json`, `tests/appearance-geometry.test.ts` | Dịch 100% nhãn tự nhiên VI/EN, mã lỗi `INVALID_SIGNING_APPEARANCE`, và unit test Vitest cho hình học tọa độ & clamping |

### 3.4. Tài Liệu (`docs/`)
* `[MODIFY]` `docs/quicksign_api_specification.md`: Đặc tả `PUT /api/v1/certificates/{id}/appearance` và form field `appearance` trên `POST /api/v1/sign/pdf`.
* `[MODIFY]` `docs/error_codes.md`: Đăng ký `INVALID_SIGNING_APPEARANCE`.

---

## 4. Error Codes Impact

| Error Code | HTTP Status | Origin Service | Technical Description | Vietnamese UI Message (`vi`) | English UI Message (`en`) |
| :--- | :---: | :---: | :--- | :--- | :--- |
| `INVALID_SIGNING_APPEARANCE` | `400` | `.NET` / `Go` | Invalid signing appearance JSON, coordinates, offset, or custom paper size | Cấu hình vị trí ký hoặc khổ giấy không hợp lệ. Vui lòng kiểm tra lại thông số. | Invalid signing appearance or paper size configuration. Please review your settings. |

*(Cần cập nhật đồng bộ tại `QuickSignDomainErrorCodes.cs`, `docs/error_codes.md`, và `src/web/src/locales/{vi,en}/errors.json`.)*

---

## 5. Performance & Background Offloading
* **Xử lý PDF nhiều trang (`ALL_PAGES`)**: Khi stamp toàn bộ các trang, tái sử dụng cùng 1 ảnh QR PNG đã encode 1 lần duy nhất (không encode lại N lần) và giữ giới hạn dung lượng upload $\le 20\text{ MB}$.
* **Tối ưu EF Core & Cache**: Xóa Redis cache `cert:{id}` trong `UpdateAppearanceAsync`; các truy vấn đọc tiếp tục dùng `.AsNoTracking()`.
* **Background Offloading**: Việc upload bản PDF đã ký lên S3 tiếp tục chạy qua Bounded Worker Pool bất đồng bộ đã triển khai ở `SigningService`, không tăng độ trễ trả về tệp đã ký.

---

## 6. Execution Checklist

- [ ] **Bước 0:** Chuyển trạng thái file plan từ `DRAFT` $\rightarrow$ `APPROVED` $\rightarrow$ `IN_PROGRESS` sau khi chốt các điểm mở & được duyệt.
- [ ] **Bước 1 (`.NET` Domain & EF Core):** Tạo 4 Enums, Value Object `SigningAppearance`, cập nhật `Certificate`, `CertificateManager`, `CertificateConfiguration` (`jsonb` + `ValueComparer`), tạo & áp dụng migration `AddCertificateSigningAppearance`.
- [ ] **Bước 2 (`.NET` Application, Validators & HttpApi):** Tạo DTOs, FluentValidators, cập nhật `CertificateAppService` (`IssueCertificateAsync`, `RotateDefaultCertificateAsync` kế thừa appearance, `UpdateAppearanceAsync` + xóa cache Redis) và `CertificatesController` (`PUT /appearance`); chạy `dotnet build -c Release -m:1` & `dotnet test -c Release -m:1 --no-build`.
- [ ] **Bước 3a (`Go` POC Thư Viện PDF — Gate Kỹ Thuật):** Kiểm chứng tương thích thực tế giữa Stage 1 (`pdfcpu` stamp text/QR xoay $0^\circ$/$90^\circ$ + URI Link Annotation + xử lý `/Rotate`/`CropBox` + font TTF tiếng Việt) và Stage 2 (`digitorus/pdfsign` PAdES signing + `VerifyPdfPades` + tamper test).
- [ ] **Bước 3b (`Go` Full Implementation):** Cập nhật `signing.go`, `verification.go`, `outbound.go`, `pgx_repository.go`, `sign_handler.go`, `signing_service.go`, `stamper.go`, `pades_adapter.go`; chạy `go vet ./...` & `go test -v ./internal/... ./tests/unit/...`.
- [ ] **Bước 4 (`Next.js` Web Portal):** Tạo `appearance-geometry.ts`, `signing-appearance-editor.tsx`, cập nhật `certificate.types.ts`, `signing.types.ts`, `certificate.service.ts`, `crypto.service.ts`, `certificates-manager.tsx`, `signing-studio.tsx`, `locales/{vi,en}/*`, và `tests/appearance-geometry.test.ts`; chạy `npm run typecheck`, `npm run test`, `npm run build`.
- [ ] **Bước 5 (Docs & Handover):** Cập nhật `docs/quicksign_api_specification.md`, `docs/error_codes.md`, đánh dấu `COMPLETED`, chuyển plan sang `docs/plans/archived/` và cập nhật `walkthrough.md`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Tầng | Kết Quả Kỳ Vọng |
| :--- | :--- | :---: | :--- |
| **Happy Path** | Tạo chứng thư kèm `signingAppearance`, chỉnh sửa qua `PUT /api/v1/certificates/{id}/appearance`, và xoay vòng chứng thư mặc định (`Rotate`) | `.NET` | Lưu & trả đúng JSONB, xóa cache Redis `cert:{id}`, chứng thư sau Rotate kế thừa đúng `signingAppearance` |
| **Happy Path** | Ký PDF chế độ `COORDINATE` trên PDF 3 trang | `Go` | Khung ký & URI link chỉ xuất hiện ở trang 3, nằm đúng tỷ lệ và được clamp an toàn trong trang |
| **Happy Path** | Ký PDF chế độ `MARGIN` ở cả 4 cạnh (`TOP`/`BOTTOM`/`LEFT`/`RIGHT`) với `ALL_PAGES` và `LAST_PAGE` | `Go` | Dải chữ hiển thị đúng hướng (ngang/xoay $90^\circ$), không vẽ thừa khung góc dưới phải, đúng phạm vi trang, bấm link mở `/verify/{docCode}` |
| **Happy Path** | Gửi override `appearance` trên `POST /api/v1/sign/pdf` | `Go` & `Web` | Áp dụng cấu hình override cho đúng file đó mà không thay đổi `signing_appearance` trong DB |
| **Edge / Boundary** | PDF trộn trang A4 dọc & ngang, hoặc trang có `/Rotate 90`, hoặc chứng thư cũ có `signing_appearance = NULL` | `Go` | Tự dùng kích thước trang thực tế / fallback `DefaultSigningAppearance()` mà không lỗi hay tràn lề |
| **Edge / Boundary** | Nhập `xRatio = 1.5`, `offsetPt = 2`, hoặc `paperSize = CUSTOM` thiếu kích thước | `.NET` & `Go` | Trả `400 INVALID_SIGNING_APPEARANCE` |
| **Edge / Boundary** | Kéo khung ký sát mép trên canvas preview mobile (`375px`) | `Web` | Tọa độ tự động clamp gọn trong vùng hợp lệ, nút chạm $\ge 44\text{px}$ |
| **Security / Failure** | Sửa 1 byte trong chuỗi URI link xác minh trên PDF đã ký | `Go` | `VerifyPdfPades` / `/api/v1/verify/file` phát hiện và trả `TAMPERED_CONTENT` |
| **Security / Failure** | User A gọi `PUT /certificates/{id}/appearance` trên chứng thư của User B hoặc chứng thư đã `REVOKED` | `.NET` | Trả `403 UNAUTHORIZED_CERTIFICATE_ACCESS` hoặc `400 CERT_INACTIVE` |
