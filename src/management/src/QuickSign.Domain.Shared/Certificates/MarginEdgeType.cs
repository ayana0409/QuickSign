using System.Text.Json.Serialization;
using QuickSign.Domain.Shared.Serialization;

namespace QuickSign.Domain.Shared.Certificates;

/// <summary>
/// Page margin edge where the signature banner is stamped in MARGIN mode.
/// </summary>
[JsonConverter(typeof(SnakeCaseUpperJsonStringEnumConverter<MarginEdgeType>))]
public enum MarginEdgeType
{
    Bottom = 1,
    Top = 2,
    Left = 3,
    Right = 4
}
