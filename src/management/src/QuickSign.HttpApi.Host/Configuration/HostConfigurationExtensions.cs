using System.Diagnostics;
using System.Globalization;
using System.Security.Claims;
using System.Text.Json;
using System.Threading.RateLimiting;
using Microsoft.AspNetCore.Authentication.JwtBearer;
using Microsoft.AspNetCore.Mvc;
using Microsoft.IdentityModel.Protocols;
using Microsoft.IdentityModel.Protocols.OpenIdConnect;
using Microsoft.IdentityModel.Tokens;
using Microsoft.OpenApi;
using QuickSign.Application;
using QuickSign.Domain;
using QuickSign.Domain.Shared;
using QuickSign.EntityFrameworkCore;
using QuickSign.HttpApi;
using QuickSign.HttpApi.Host.BackgroundServices;
using QuickSign.HttpApi.Host.Filters;
using QuickSign.HttpApi.Host.Middlewares;
using QuickSign.Infrastructure;

namespace QuickSign.HttpApi.Host.Configuration;

/// <summary>
/// Extension methods for registering host dependencies, configuring authentication, CORS, Swagger, and HTTP request pipeline.
/// </summary>
public static class HostConfigurationExtensions
{
    private const string DefaultCorsPolicyName = "DefaultCorsPolicy";

    /// <summary>
    /// Registers all application layers, API behavior, JWT authentication, CORS, and Swagger generator.
    /// </summary>
    public static IServiceCollection AddHostServices(
        this IServiceCollection services,
        IConfiguration configuration,
        IHostEnvironment environment)
    {
        services.AddLayeredArchitectureServices(configuration);
        services.ConfigureApiBehavior();
        services.ConfigureJwtAuthentication(configuration, environment);
        services.ConfigureCorsPolicy(configuration);
        services.ConfigureRateLimiting(configuration);
        services.ConfigureSwagger();

        return services;
    }

    /// <summary>
    /// Configures the complete HTTP request middleware pipeline.
    /// </summary>
    public static WebApplication UseHostPipeline(this WebApplication app)
    {
        // Global exception handling
        app.UseMiddleware<BusinessExceptionHandlingMiddleware>();

        // Swagger and API documentation (restricted to local Development to avoid exposing schema in Production)
        if (app.Environment.IsDevelopment())
        {
            app.UseSwaggerDocumentation();
        }

        // Security, Routing, and Controllers
        app.UseCors(DefaultCorsPolicyName);
        app.UseRateLimiter();
        app.UseAuthentication();
        app.UseAuthorization();
        app.MapGet("/health", () => Results.Ok(new
        {
            status = "healthy",
            service = "quicksign-management",
            timestamp = DateTimeOffset.UtcNow.ToString("O")
        })).AllowAnonymous();
        app.MapControllers();

        return app;
    }

    /// <summary>
    /// Configures Swagger and Swagger UI endpoints including root redirect.
    /// </summary>
    public static WebApplication UseSwaggerDocumentation(this WebApplication app)
    {
        app.UseSwagger();
        app.UseSwaggerUI(c =>
        {
            c.SwaggerEndpoint("/swagger/v1/swagger.json", "QuickSign Management API v1");
            c.RoutePrefix = "swagger";
            c.DocumentTitle = "QuickSign API Documentation";
            c.DisplayRequestDuration();
        });

        // Redirect root URL to Swagger UI for convenient developer navigation
        app.MapGet("/", () => Results.Redirect("/swagger"));

        return app;
    }

    /// <summary>
    /// Registers dependencies from all architectural layers (Domain, Application, Infrastructure, EF Core, HttpApi).
    /// </summary>
    private static IServiceCollection AddLayeredArchitectureServices(this IServiceCollection services, IConfiguration configuration)
    {
        services.AddHttpContextAccessor();
        services.AddDomainServices();
        services.AddApplicationServices();
        services.AddEntityFrameworkCoreServices(configuration);
        services.AddInfrastructureServices(configuration);
        services.AddHttpApiControllers();
        services.AddHostedService<StorageCleanupBackgroundService>();

        return services;
    }

    /// <summary>
    /// Configures uniform 400 Bad Request responses for FluentValidation and model binding errors.
    /// </summary>
    private static IServiceCollection ConfigureApiBehavior(this IServiceCollection services)
    {
        services.AddScoped<FluentValidationActionFilter>();
        services.Configure<MvcOptions>(options =>
        {
            options.Filters.AddService<FluentValidationActionFilter>();
        });

        services.Configure<ApiBehaviorOptions>(options =>
        {
            options.InvalidModelStateResponseFactory = context =>
            {
                var traceId = Activity.Current?.Id ?? context.HttpContext.TraceIdentifier;
                var errors = context.ModelState
                    .Where(e => e.Value?.Errors.Count > 0)
                    .ToDictionary(
                        kvp => JsonNamingPolicy.CamelCase.ConvertName(kvp.Key),
                        kvp => (object)kvp.Value!.Errors.Select(err => err.ErrorMessage).ToArray()
                    );

                var payload = new Dictionary<string, object?>
                {
                    ["errorCode"] = QuickSignDomainErrorCodes.InvalidPayload,
                    ["httpStatus"] = StatusCodes.Status400BadRequest,
                    ["timestamp"] = DateTimeOffset.UtcNow.ToString("O"),
                    ["traceId"] = traceId,
                    ["details"] = errors
                };

                return new BadRequestObjectResult(payload);
            };
        });

        return services;
    }

    /// <summary>
    /// Configures JWT Bearer authentication against the configured SSO Identity Provider.
    /// </summary>
    private static IServiceCollection ConfigureJwtAuthentication(
        this IServiceCollection services,
        IConfiguration configuration,
        IHostEnvironment environment)
    {
        var identityAuthority = configuration["SsoIdentity:Authority"];
        if (string.IsNullOrWhiteSpace(identityAuthority))
        {
            throw new InvalidOperationException("Configuration 'SsoIdentity:Authority' is required and cannot be empty.");
        }

        var normalizedAuthority = identityAuthority.TrimEnd('/');
        var allowInsecureTls = environment.IsDevelopment()
            && configuration.GetValue<bool>("SsoIdentity:AllowInsecureTls");

        services.AddAuthentication(options =>
        {
            options.DefaultAuthenticateScheme = JwtBearerDefaults.AuthenticationScheme;
            options.DefaultChallengeScheme = JwtBearerDefaults.AuthenticationScheme;
        })
        .AddJwtBearer(options =>
        {
            options.Authority = normalizedAuthority;
            options.RequireHttpsMetadata = !allowInsecureTls;
            // Preserve raw JWT claim names ("role", "sub", "preferred_username") instead of remapping to WS-Fed URIs
            options.MapInboundClaims = false;

            var authorityUri = new Uri(normalizedAuthority);
            var metadataAddress = $"{normalizedAuthority}/.well-known/openid-configuration";
            var backchannelClient = allowInsecureTls
                ? new HttpClient(new HttpClientHandler
                {
                    ServerCertificateCustomValidationCallback = HttpClientHandler.DangerousAcceptAnyServerCertificateValidator
                })
                : new HttpClient();

            var innerRetriever = new HttpDocumentRetriever(backchannelClient)
            {
                RequireHttps = !allowInsecureTls
            };
            options.ConfigurationManager = new ConfigurationManager<OpenIdConnectConfiguration>(
                metadataAddress,
                new OpenIdConnectConfigurationRetriever(),
                new SameHostHttpsUpgradingDocumentRetriever(innerRetriever, authorityUri));

            options.TokenValidationParameters = new TokenValidationParameters
            {
                ValidateIssuer = true,
                ValidIssuers = new[]
                {
                    normalizedAuthority,
                    normalizedAuthority + "/"
                },
                ValidateAudience = false, // SSO JWT tokens do not enforce strict audience validation
                ValidateLifetime = true,
                ClockSkew = TimeSpan.FromMinutes(5),
                RoleClaimType = "role",
                NameClaimType = "preferred_username"
            };

            options.Events = new JwtBearerEvents
            {
                OnMessageReceived = context =>
                {
                    var authHeader = context.Request.Headers.Authorization.ToString();
                    if (!string.IsNullOrWhiteSpace(authHeader))
                    {
                        var parts = authHeader.Split(' ', StringSplitOptions.RemoveEmptyEntries);
                        if (parts.Length >= 2 && parts[0].Equals("Bearer", StringComparison.OrdinalIgnoreCase))
                        {
                            context.Token = parts[^1].Trim();
                        }
                        else if (parts.Length == 1 && !parts[0].Equals("Bearer", StringComparison.OrdinalIgnoreCase))
                        {
                            context.Token = parts[0].Trim();
                        }
                    }

                    return Task.CompletedTask;
                },
                OnChallenge = async context =>
                {
                    // Suppress default challenge response to return unified JSON error payload
                    context.HandleResponse();
                    context.Response.StatusCode = StatusCodes.Status401Unauthorized;
                    context.Response.ContentType = "application/json";

                    var traceId = Activity.Current?.Id ?? context.HttpContext.TraceIdentifier;
                    if (context.AuthenticateFailure != null)
                    {
                        var logger = context.HttpContext.RequestServices
                            .GetRequiredService<ILoggerFactory>()
                            .CreateLogger("QuickSign.JwtBearer");
                        logger.LogWarning(
                            context.AuthenticateFailure,
                            "JWT authentication challenge triggered (TraceId={TraceId}): {Reason}",
                            traceId,
                            context.AuthenticateFailure.Message);
                    }

                    var payload = new Dictionary<string, object?>
                    {
                        ["errorCode"] = QuickSignDomainErrorCodes.Unauthorized,
                        ["httpStatus"] = StatusCodes.Status401Unauthorized,
                        ["timestamp"] = DateTimeOffset.UtcNow.ToString("O"),
                        ["traceId"] = traceId
                    };

                    if (environment.IsDevelopment())
                    {
                        payload["message"] = context.AuthenticateFailure?.Message
                            ?? context.ErrorDescription
                            ?? context.Error
                            ?? "User is not authenticated or token is invalid.";
                    }

                    var json = JsonSerializer.Serialize(payload, new JsonSerializerOptions
                    {
                        PropertyNamingPolicy = JsonNamingPolicy.CamelCase
                    });

                    await context.Response.WriteAsync(json);
                },
                OnForbidden = async context =>
                {
                    context.Response.StatusCode = StatusCodes.Status403Forbidden;
                    context.Response.ContentType = "application/json";

                    var traceId = Activity.Current?.Id ?? context.HttpContext.TraceIdentifier;
                    var payload = new Dictionary<string, object?>
                    {
                        ["errorCode"] = QuickSignDomainErrorCodes.ForbiddenAccess,
                        ["httpStatus"] = StatusCodes.Status403Forbidden,
                        ["timestamp"] = DateTimeOffset.UtcNow.ToString("O"),
                        ["traceId"] = traceId
                    };

                    var json = JsonSerializer.Serialize(payload, new JsonSerializerOptions
                    {
                        PropertyNamingPolicy = JsonNamingPolicy.CamelCase
                    });

                    await context.Response.WriteAsync(json);
                }
            };
        });

        services.AddAuthorization(options =>
        {
            // Match CurrentUserService.IsAdmin: case-insensitive, comma-separated role claim support for Admin & sso-admin
            options.AddPolicy(AuthorizationPolicies.AdminOnly, policy =>
                policy
                    .RequireAuthenticatedUser()
                    .RequireAssertion(ctx =>
                    ctx.User.Claims
                        .Where(c => c.Type == "role"
                            || c.Type == ClaimTypes.Role
                            || c.Type == "http://schemas.microsoft.com/ws/2008/06/identity/claims/role")
                        .SelectMany(c => c.Value.Split(',', StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries))
                        .Any(r => string.Equals(r, "Admin", StringComparison.OrdinalIgnoreCase)
                            || string.Equals(r, "sso-admin", StringComparison.OrdinalIgnoreCase))));
        });

        return services;
    }

    /// <summary>
    /// Configures Cross-Origin Resource Sharing (CORS) with Fail-Fast validation of allowed origins.
    /// </summary>
    private static IServiceCollection ConfigureCorsPolicy(this IServiceCollection services, IConfiguration configuration)
    {
        var allowedOrigins = configuration.GetSection("Cors:AllowedOrigins").Get<string[]>();
        if (allowedOrigins == null || allowedOrigins.Length == 0)
        {
            throw new InvalidOperationException("Configuration 'Cors:AllowedOrigins' is required and cannot be empty.");
        }

        services.AddCors(options =>
        {
            options.AddPolicy(DefaultCorsPolicyName, policy =>
            {
                policy.WithOrigins(allowedOrigins)
                    .AllowAnyHeader()
                    .AllowAnyMethod()
                    .AllowCredentials();
            });
        });

        return services;
    }

    /// <summary>
    /// Configures high-performance in-memory IP-partitioned rate limiting with separate quotas for Auth vs API endpoints.
    /// </summary>
    private static IServiceCollection ConfigureRateLimiting(this IServiceCollection services, IConfiguration configuration)
    {
        var rlOptions = configuration.GetSection(RateLimitingOptions.SectionName).Get<RateLimitingOptions>()
            ?? new RateLimitingOptions();
        var ipResolver = new ClientIpResolver(rlOptions.TrustedProxyCidrs);
        services.AddSingleton(ipResolver);

        services.AddRateLimiter(options =>
        {
            options.RejectionStatusCode = StatusCodes.Status429TooManyRequests;

            options.OnRejected = async (context, cancellationToken) =>
            {
                var httpContext = context.HttpContext;
                var retryAfterSeconds = context.Lease.TryGetMetadata(MetadataName.RetryAfter, out var retryAfter)
                    ? Math.Max(1, (int)Math.Ceiling(retryAfter.TotalSeconds))
                    : 1;

                httpContext.Response.StatusCode = StatusCodes.Status429TooManyRequests;
                httpContext.Response.ContentType = "application/json; charset=utf-8";
                httpContext.Response.Headers.RetryAfter = retryAfterSeconds.ToString(CultureInfo.InvariantCulture);

                var traceId = Activity.Current?.Id ?? httpContext.TraceIdentifier;
                var payload = new
                {
                    errorCode = QuickSignDomainErrorCodes.RateLimitExceeded,
                    httpStatus = StatusCodes.Status429TooManyRequests,
                    timestamp = DateTimeOffset.UtcNow.ToString("O"),
                    traceId
                };

                await httpContext.Response.WriteAsync(JsonSerializer.Serialize(payload), cancellationToken);
            };

            options.GlobalLimiter = PartitionedRateLimiter.Create<HttpContext, string>(httpContext =>
            {
                if (!rlOptions.Enabled)
                {
                    return RateLimitPartition.GetNoLimiter("disabled");
                }

                var path = httpContext.Request.Path.Value ?? string.Empty;
                if (path.Equals("/health", StringComparison.OrdinalIgnoreCase)
                    || path.StartsWith("/swagger", StringComparison.OrdinalIgnoreCase))
                {
                    return RateLimitPartition.GetNoLimiter("exempt");
                }

                var clientIp = ipResolver.Resolve(httpContext);
                var isAuthRoute = path.StartsWith("/api/v1/auth/", StringComparison.OrdinalIgnoreCase);

                if (isAuthRoute)
                {
                    var authRpm = Math.Max(1, rlOptions.AuthRequestsPerMinute);
                    var authBurst = Math.Max(1, rlOptions.AuthBurst);
                    return RateLimitPartition.GetTokenBucketLimiter(
                        $"auth:{clientIp}",
                        _ => new TokenBucketRateLimiterOptions
                        {
                            TokenLimit = authBurst,
                            TokensPerPeriod = authRpm,
                            ReplenishmentPeriod = TimeSpan.FromMinutes(1),
                            AutoReplenishment = true,
                            QueueLimit = 0
                        });
                }

                var apiRpm = Math.Max(1, rlOptions.ApiRequestsPerMinute);
                var apiBurst = Math.Max(1, rlOptions.ApiBurst);
                return RateLimitPartition.GetTokenBucketLimiter(
                    $"api:{clientIp}",
                    _ => new TokenBucketRateLimiterOptions
                    {
                        TokenLimit = apiBurst,
                        TokensPerPeriod = apiRpm,
                        ReplenishmentPeriod = TimeSpan.FromMinutes(1),
                        AutoReplenishment = true,
                        QueueLimit = 0
                    });
            });
        });

        return services;
    }

    /// <summary>
    /// Configures Swagger generator with OpenAPI v1 specifications, Bearer JWT, and API Key authentication schemes.
    /// </summary>
    private static IServiceCollection ConfigureSwagger(this IServiceCollection services)
    {
        services.AddEndpointsApiExplorer();
        services.AddSwaggerGen(options =>
        {
            options.SwaggerDoc("v1", new OpenApiInfo
            {
                Title = "QuickSign Management Service API",
                Version = "v1",
                Description = "Core management, certificate lifecycle, and document verification API for QuickSign platform."
            });

            options.AddSecurityDefinition("Bearer", new OpenApiSecurityScheme
            {
                Description = "Enter your JWT Bearer token. You can paste the raw token (eyJ...) or Bearer {token}.",
                Name = "Authorization",
                In = ParameterLocation.Header,
                Type = SecuritySchemeType.Http,
                Scheme = "bearer",
                BearerFormat = "JWT"
            });

            options.AddSecurityDefinition("ApiKey", new OpenApiSecurityScheme
            {
                Description = "API Key authentication header for external client integrations. Format: qs_live_...",
                Name = "X-API-Key",
                In = ParameterLocation.Header,
                Type = SecuritySchemeType.ApiKey,
                Scheme = "ApiKey"
            });

            options.AddSecurityRequirement((doc) => new OpenApiSecurityRequirement
            {
                {
                    new OpenApiSecuritySchemeReference("Bearer", doc),
                    new List<string>()
                }
            });

            // Include XML comments from compiled assemblies for rich Swagger UI documentation
            var xmlFiles = new[]
            {
                $"{typeof(HostConfigurationExtensions).Assembly.GetName().Name}.xml",
                "QuickSign.HttpApi.xml",
                "QuickSign.Application.Contracts.xml"
            };

            foreach (var xmlFile in xmlFiles)
            {
                var xmlPath = Path.Combine(AppContext.BaseDirectory, xmlFile);
                if (File.Exists(xmlPath))
                {
                    options.IncludeXmlComments(xmlPath);
                }
            }
        });

        return services;
    }

    /// <summary>
    /// Upgrades http:// jwks_uri advertised by OIDC discovery behind TLS-terminating reverse proxies
    /// to https:// when the host matches the configured HTTPS authority, keeping strict TLS enabled.
    /// </summary>
    private sealed class SameHostHttpsUpgradingDocumentRetriever : IDocumentRetriever
    {
        private readonly IDocumentRetriever _inner;
        private readonly Uri _authorityUri;

        public SameHostHttpsUpgradingDocumentRetriever(IDocumentRetriever inner, Uri authorityUri)
        {
            _inner = inner;
            _authorityUri = authorityUri;
        }

        public Task<string> GetDocumentAsync(string address, CancellationToken cancel)
        {
            if (Uri.TryCreate(address, UriKind.Absolute, out var targetUri)
                && string.Equals(_authorityUri.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase)
                && string.Equals(targetUri.Scheme, Uri.UriSchemeHttp, StringComparison.OrdinalIgnoreCase)
                && string.Equals(targetUri.Host, _authorityUri.Host, StringComparison.OrdinalIgnoreCase))
            {
                var builder = new UriBuilder(targetUri)
                {
                    Scheme = Uri.UriSchemeHttps,
                    Port = targetUri.IsDefaultPort ? -1 : targetUri.Port
                };
                address = builder.Uri.ToString();
            }

            return _inner.GetDocumentAsync(address, cancel);
        }
    }
}
