using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Application.Contracts.DTOs.Certificates;

public sealed class SigningAppearanceDto
{
    public PaperSizeType PaperSize { get; set; } = PaperSizeType.A4Portrait;
    public CustomPaperDimensionsDto? CustomPaper { get; set; }
    public SigningAppearanceMode Mode { get; set; } = SigningAppearanceMode.Coordinate;
    public CoordinatePlacementDto? Coordinate { get; set; }
    public MarginPlacementDto? Margin { get; set; }
    public bool IncludeVerifyLink { get; set; } = true;
}

public sealed class CustomPaperDimensionsDto
{
    public double WidthPt { get; set; } = 595;
    public double HeightPt { get; set; } = 842;
}

public sealed class CoordinatePlacementDto
{
    public string PageTarget { get; set; } = "LAST";
    public double XRatio { get; set; } = 0.60;
    public double YRatio { get; set; } = 0.05;
    public double WidthPt { get; set; } = 200;
    public double HeightPt { get; set; } = 60;
}

public sealed class MarginPlacementDto
{
    public MarginEdgeType Edge { get; set; } = MarginEdgeType.Bottom;
    public double OffsetPt { get; set; } = 14;
    public SigningPageScopeType PageScope { get; set; } = SigningPageScopeType.AllPages;
    public bool ShowQr { get; set; }
}
