# syntax=docker/dockerfile:1

# ==============================================================================
# Stage 1: Restore, Build & Test Gate (shared across Host and DbMigrator targets)
# ==============================================================================
FROM mcr.microsoft.com/dotnet/sdk:10.0 AS build

WORKDIR /src

# Copy solution and project manifests first to maximize NuGet restore layer caching
COPY QuickSign.sln nuget.config ./
COPY src/QuickSign.Domain.Shared/QuickSign.Domain.Shared.csproj src/QuickSign.Domain.Shared/
COPY src/QuickSign.Domain/QuickSign.Domain.csproj src/QuickSign.Domain/
COPY src/QuickSign.Application.Contracts/QuickSign.Application.Contracts.csproj src/QuickSign.Application.Contracts/
COPY src/QuickSign.Application/QuickSign.Application.csproj src/QuickSign.Application/
COPY src/QuickSign.EntityFrameworkCore/QuickSign.EntityFrameworkCore.csproj src/QuickSign.EntityFrameworkCore/
COPY src/QuickSign.Infrastructure/QuickSign.Infrastructure.csproj src/QuickSign.Infrastructure/
COPY src/QuickSign.HttpApi/QuickSign.HttpApi.csproj src/QuickSign.HttpApi/
COPY src/QuickSign.DbMigrator/QuickSign.DbMigrator.csproj src/QuickSign.DbMigrator/
COPY src/QuickSign.HttpApi.Host/QuickSign.HttpApi.Host.csproj src/QuickSign.HttpApi.Host/
COPY test/QuickSign.Domain.Tests/QuickSign.Domain.Tests.csproj test/QuickSign.Domain.Tests/
COPY test/QuickSign.Application.Tests/QuickSign.Application.Tests.csproj test/QuickSign.Application.Tests/
COPY test/QuickSign.Infrastructure.Tests/QuickSign.Infrastructure.Tests.csproj test/QuickSign.Infrastructure.Tests/

RUN --mount=type=cache,id=nuget,target=/root/.nuget/packages \
    dotnet restore QuickSign.sln

# Copy remaining source files and run Release build + full automated test gate
COPY . .

RUN --mount=type=cache,id=nuget,target=/root/.nuget/packages \
    dotnet build QuickSign.sln -c Release --no-restore -p:NuGetAudit=false

RUN dotnet test test/QuickSign.Domain.Tests/QuickSign.Domain.Tests.csproj --no-build -c Release --verbosity minimal && \
    dotnet test test/QuickSign.Application.Tests/QuickSign.Application.Tests.csproj --no-build -c Release --verbosity minimal && \
    dotnet test test/QuickSign.Infrastructure.Tests/QuickSign.Infrastructure.Tests.csproj --no-build -c Release --verbosity minimal

# ==============================================================================
# Stage 2: Publish Artifacts
# ==============================================================================
FROM build AS publish-migrator
RUN --mount=type=cache,id=nuget,target=/root/.nuget/packages \
    dotnet publish src/QuickSign.DbMigrator/QuickSign.DbMigrator.csproj -c Release --no-restore -p:NuGetAudit=false -o /app/migrator

FROM build AS publish-host
RUN --mount=type=cache,id=nuget,target=/root/.nuget/packages \
    dotnet publish src/QuickSign.HttpApi.Host/QuickSign.HttpApi.Host.csproj -c Release --no-restore -p:NuGetAudit=false -o /app/host

# ==============================================================================
# Target 1: One-Shot EF Core Database Migrator
# ==============================================================================
FROM mcr.microsoft.com/dotnet/runtime:10.0 AS migrator

WORKDIR /app
COPY --from=publish-migrator /app/migrator ./

USER $APP_UID
ENTRYPOINT ["dotnet", "QuickSign.DbMigrator.dll"]

# ==============================================================================
# Target 2: ASP.NET Core Management API Host (Default Target)
# ==============================================================================
FROM mcr.microsoft.com/dotnet/aspnet:10.0 AS host

RUN apt-get update \
    && apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/*

ENV ASPNETCORE_HTTP_PORTS=8080

WORKDIR /app
COPY --from=publish-host /app/host ./

USER $APP_UID
EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=5s --start-period=15s --retries=5 \
    CMD curl -fsS http://127.0.0.1:8080/health >/dev/null || exit 1

ENTRYPOINT ["dotnet", "QuickSign.HttpApi.Host.dll"]
