using System.Text.Json.Serialization;
using QuickSign.Domain.Shared.Serialization;

namespace QuickSign.Domain.Shared.Certificates;

/// <summary>
/// Reference paper size preset used for UI preview proportions and fallback dimensions.
/// </summary>
[JsonConverter(typeof(SnakeCaseUpperJsonStringEnumConverter<PaperSizeType>))]
public enum PaperSizeType
{
    Auto = 0,
    A4Portrait = 1,
    A4Landscape = 2,
    Letter = 3,
    Custom = 4
}
