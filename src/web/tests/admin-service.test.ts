import { afterEach, describe, expect, it, vi } from "vitest";
import { tokenMemory } from "@/lib/token-memory";
import { adminService } from "@/services/admin.service";

function createTestJwt(): string {
  const payload = Buffer.from(
    JSON.stringify({
      sub: "admin-1",
      role: "Admin",
      exp: Math.floor(Date.now() / 1000) + 3600,
    })
  ).toString("base64url");
  return `header.${payload}.sig`;
}

describe("adminService", () => {
  afterEach(() => {
    tokenMemory.clear();
    vi.unstubAllGlobals();
  });

  it("calls GET /admin/stats/overview with Bearer token", async () => {
    const token = createTestJwt();
    tokenMemory.setAccessToken(token);

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          totalSignedDocuments: 10,
          totalVerifications: 50,
          uniqueVerifications: 30,
          tamperedAlerts: 1,
          activeCertificates: 4,
          activeApiKeys: 2,
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetchMock);

    const res = await adminService.getSystemOverview();

    expect(res.totalSignedDocuments).toBe(10);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/admin\/stats\/overview$/);
    expect((init.headers as Record<string, string>).Authorization).toBe(
      `Bearer ${token}`
    );
  });

  it("calls GET /admin/certificates with encoded query string", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ items: [], totalCount: 0 }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      })
    );
    vi.stubGlobal("fetch", fetchMock);

    await adminService.getAllCertificates({
      status: 1,
      search: "Cong Ty ABC",
      skipCount: 10,
      maxResultCount: 10,
    });

    const [url] = fetchMock.mock.calls[0] as [string];
    expect(url).toContain(
      "/admin/certificates?status=1&search=Cong+Ty+ABC&skipCount=10&maxResultCount=10"
    );
  });

  it("calls PUT /admin/certificates/{id}/revoke", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);

    await adminService.revokeAnyCertificate("cert-uuid-123", {
      reason: "Key compromised",
    });

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/admin\/certificates\/cert-uuid-123\/revoke$/);
    expect(init.method).toBe("PUT");
  });

  it("calls GET /admin/storage/summary", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          totalPdfDocuments: 50,
          storedPdfDocuments: 30,
          purgedPdfDocuments: 20,
          activeJob: null,
          lastJob: null,
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetchMock);

    const summary = await adminService.getStorageSummary();
    expect(summary.storedPdfDocuments).toBe(30);
    const [url] = fetchMock.mock.calls[0] as [string];
    expect(url).toMatch(/\/admin\/storage\/summary$/);
  });

  it("calls POST /admin/storage/cleanup/preview", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          olderThanDays: 90,
          cutoffUtc: "2026-08-28T00:00:00Z",
          totalMatchedCount: 15,
          sampleItems: [],
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetchMock);

    const preview = await adminService.previewStorageCleanup({
      olderThanDays: 90,
      search: "user-01",
    });
    expect(preview.totalMatchedCount).toBe(15);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/admin\/storage\/cleanup\/preview$/);
    expect(init.method).toBe("POST");
  });

  it("calls POST /admin/storage/cleanup and handles 202 Accepted", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          jobId: "job-123",
          status: "QUEUED",
          olderThanDays: 90,
          cutoffUtc: "2026-08-28T00:00:00Z",
          totalCandidates: 15,
          processedCount: 0,
          deletedCount: 0,
          failedCount: 0,
          dbSyncPendingCount: 0,
          createdAtUtc: "2026-11-26T00:00:00Z",
          triggeredByUserId: "admin-1",
        }),
        { status: 202, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetchMock);

    const job = await adminService.enqueueStorageCleanup({ olderThanDays: 90 });
    expect(job.jobId).toBe("job-123");
    expect(job.status).toBe("QUEUED");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/admin\/storage\/cleanup$/);
    expect(init.method).toBe("POST");
  });

  it("calls GET /admin/storage/cleanup/jobs/{jobId}", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          jobId: "job-123",
          status: "COMPLETED",
          olderThanDays: 90,
          cutoffUtc: "2026-08-28T00:00:00Z",
          totalCandidates: 15,
          processedCount: 15,
          deletedCount: 15,
          failedCount: 0,
          dbSyncPendingCount: 0,
          createdAtUtc: "2026-11-26T00:00:00Z",
          triggeredByUserId: "admin-1",
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetchMock);

    const job = await adminService.getStorageCleanupJob("job-123");
    expect(job.status).toBe("COMPLETED");
    const [url] = fetchMock.mock.calls[0] as [string];
    expect(url).toMatch(/\/admin\/storage\/cleanup\/jobs\/job-123$/);
  });
});
