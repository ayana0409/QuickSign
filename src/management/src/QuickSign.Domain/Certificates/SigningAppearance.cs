using System.Text.Json.Serialization;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.SeedWork;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Domain.Certificates;

/// <summary>
/// Immutable Value Object defining how a certificate renders visual PDF signatures and verification links.
/// Persisted as PostgreSQL JSONB and shared cleanly with the Go Crypto Engine.
/// </summary>
public sealed class SigningAppearance : ValueObject
{
    public const double MinCustomPaperPt = 100;
    public const double MaxCustomPaperPt = 3000;
    public const double MinBoxWidthPt = 80;
    public const double MaxBoxWidthPt = 500;
    public const double MinBoxHeightPt = 24;
    public const double MaxBoxHeightPt = 300;
    public const double MinMarginOffsetPt = 8;
    public const double MaxMarginOffsetPt = 120;

    public PaperSizeType PaperSize { get; private set; }
    public CustomPaperDimensions? CustomPaper { get; private set; }
    public SigningAppearanceMode Mode { get; private set; }
    public CoordinatePlacement Coordinate { get; private set; } = CoordinatePlacement.CreateDefault();
    public MarginPlacement Margin { get; private set; } = MarginPlacement.CreateDefault();
    public bool IncludeVerifyLink { get; private set; }

    [JsonConstructor]
    public SigningAppearance(
        PaperSizeType paperSize,
        CustomPaperDimensions? customPaper,
        SigningAppearanceMode mode,
        CoordinatePlacement? coordinate,
        MarginPlacement? margin,
        bool includeVerifyLink)
    {
        var resolvedCoordinate = coordinate ?? CoordinatePlacement.CreateDefault();
        var resolvedMargin = margin ?? MarginPlacement.CreateDefault();

        if (!Enum.IsDefined(paperSize))
        {
            throw Invalid("Unsupported paper size.");
        }

        if (!Enum.IsDefined(mode))
        {
            throw Invalid("Unsupported signing appearance mode.");
        }

        if (paperSize == PaperSizeType.Custom)
        {
            if (customPaper is null)
            {
                throw Invalid("Custom paper dimensions are required when paperSize is CUSTOM.");
            }
            customPaper.Validate();
        }
        else if (customPaper is not null)
        {
            customPaper.Validate();
        }

        resolvedCoordinate.Validate();
        resolvedMargin.Validate();

        PaperSize = paperSize;
        CustomPaper = paperSize == PaperSizeType.Custom ? customPaper : null;
        Mode = mode;
        Coordinate = resolvedCoordinate;
        Margin = resolvedMargin;
        IncludeVerifyLink = includeVerifyLink;
    }

    /// <summary>
    /// Creates the platform default appearance: A4 portrait preview, bottom-right coordinate box on the last page with verify link.
    /// </summary>
    public static SigningAppearance CreateDefault()
    {
        return new SigningAppearance(
            PaperSizeType.A4Portrait,
            customPaper: null,
            SigningAppearanceMode.Coordinate,
            CoordinatePlacement.CreateDefault(),
            MarginPlacement.CreateDefault(),
            includeVerifyLink: true);
    }

    protected override IEnumerable<object?> GetEqualityComponents()
    {
        yield return PaperSize;
        yield return CustomPaper;
        yield return Mode;
        yield return Coordinate;
        yield return Margin;
        yield return IncludeVerifyLink;
    }

    private static BusinessException Invalid(string message) =>
        new(QuickSignDomainErrorCodes.InvalidSigningAppearance, message, 400);
}

public sealed class CustomPaperDimensions : ValueObject
{
    public double WidthPt { get; private set; }
    public double HeightPt { get; private set; }

    [JsonConstructor]
    public CustomPaperDimensions(double widthPt, double heightPt)
    {
        WidthPt = widthPt;
        HeightPt = heightPt;
    }

    public void Validate()
    {
        if (double.IsNaN(WidthPt) || double.IsInfinity(WidthPt) ||
            WidthPt < SigningAppearance.MinCustomPaperPt || WidthPt > SigningAppearance.MaxCustomPaperPt)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                $"Custom paper width must be between {SigningAppearance.MinCustomPaperPt} and {SigningAppearance.MaxCustomPaperPt} pt.",
                400);
        }

        if (double.IsNaN(HeightPt) || double.IsInfinity(HeightPt) ||
            HeightPt < SigningAppearance.MinCustomPaperPt || HeightPt > SigningAppearance.MaxCustomPaperPt)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                $"Custom paper height must be between {SigningAppearance.MinCustomPaperPt} and {SigningAppearance.MaxCustomPaperPt} pt.",
                400);
        }
    }

    protected override IEnumerable<object?> GetEqualityComponents()
    {
        yield return WidthPt;
        yield return HeightPt;
    }
}

public sealed class CoordinatePlacement : ValueObject
{
    public string PageTarget { get; private set; }
    public double XRatio { get; private set; }
    public double YRatio { get; private set; }
    public double WidthPt { get; private set; }
    public double HeightPt { get; private set; }

    [JsonConstructor]
    public CoordinatePlacement(string pageTarget, double xRatio, double yRatio, double widthPt, double heightPt)
    {
        PageTarget = string.IsNullOrWhiteSpace(pageTarget) ? "LAST" : pageTarget.Trim().ToUpperInvariant();
        XRatio = xRatio;
        YRatio = yRatio;
        WidthPt = widthPt;
        HeightPt = heightPt;
    }

    public static CoordinatePlacement CreateDefault() => new("LAST", 0.60, 0.05, 200, 60);

    public void Validate()
    {
        if (!string.Equals(PageTarget, "LAST", StringComparison.OrdinalIgnoreCase))
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                "Coordinate pageTarget must be 'LAST'.",
                400);
        }

        if (double.IsNaN(XRatio) || double.IsInfinity(XRatio) || XRatio < 0 || XRatio > 1)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                "Coordinate xRatio must be within [0, 1].",
                400);
        }

        if (double.IsNaN(YRatio) || double.IsInfinity(YRatio) || YRatio < 0 || YRatio > 1)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                "Coordinate yRatio must be within [0, 1].",
                400);
        }

        if (double.IsNaN(WidthPt) || double.IsInfinity(WidthPt) ||
            WidthPt < SigningAppearance.MinBoxWidthPt || WidthPt > SigningAppearance.MaxBoxWidthPt)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                $"Coordinate widthPt must be between {SigningAppearance.MinBoxWidthPt} and {SigningAppearance.MaxBoxWidthPt} pt.",
                400);
        }

        if (double.IsNaN(HeightPt) || double.IsInfinity(HeightPt) ||
            HeightPt < SigningAppearance.MinBoxHeightPt || HeightPt > SigningAppearance.MaxBoxHeightPt)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                $"Coordinate heightPt must be between {SigningAppearance.MinBoxHeightPt} and {SigningAppearance.MaxBoxHeightPt} pt.",
                400);
        }
    }

    protected override IEnumerable<object?> GetEqualityComponents()
    {
        yield return PageTarget;
        yield return XRatio;
        yield return YRatio;
        yield return WidthPt;
        yield return HeightPt;
    }
}

public sealed class MarginPlacement : ValueObject
{
    public MarginEdgeType Edge { get; private set; }
    public double OffsetPt { get; private set; }
    public SigningPageScopeType PageScope { get; private set; }
    public bool ShowQr { get; private set; }

    [JsonConstructor]
    public MarginPlacement(MarginEdgeType edge, double offsetPt, SigningPageScopeType pageScope, bool showQr)
    {
        Edge = edge;
        OffsetPt = offsetPt;
        PageScope = pageScope;
        ShowQr = showQr;
    }

    public static MarginPlacement CreateDefault() => new(MarginEdgeType.Bottom, 14, SigningPageScopeType.AllPages, false);

    public void Validate()
    {
        if (!Enum.IsDefined(Edge))
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                "Unsupported margin edge.",
                400);
        }

        if (!Enum.IsDefined(PageScope))
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                "Unsupported margin pageScope.",
                400);
        }

        if (double.IsNaN(OffsetPt) || double.IsInfinity(OffsetPt) ||
            OffsetPt < SigningAppearance.MinMarginOffsetPt || OffsetPt > SigningAppearance.MaxMarginOffsetPt)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                $"Margin offsetPt must be between {SigningAppearance.MinMarginOffsetPt} and {SigningAppearance.MaxMarginOffsetPt} pt.",
                400);
        }
    }

    protected override IEnumerable<object?> GetEqualityComponents()
    {
        yield return Edge;
        yield return OffsetPt;
        yield return PageScope;
        yield return ShowQr;
    }
}
