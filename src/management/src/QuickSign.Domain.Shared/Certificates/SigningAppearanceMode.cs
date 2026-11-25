using System.Text.Json.Serialization;
using QuickSign.Domain.Shared.Serialization;

namespace QuickSign.Domain.Shared.Certificates;

/// <summary>
/// Visual placement mode for PDF digital signatures.
/// </summary>
[JsonConverter(typeof(SnakeCaseUpperJsonStringEnumConverter<SigningAppearanceMode>))]
public enum SigningAppearanceMode
{
    Coordinate = 1,
    Margin = 2
}
