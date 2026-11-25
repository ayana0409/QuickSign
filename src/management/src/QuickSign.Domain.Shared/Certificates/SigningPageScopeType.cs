using System.Text.Json.Serialization;
using QuickSign.Domain.Shared.Serialization;

namespace QuickSign.Domain.Shared.Certificates;

/// <summary>
/// Target pages receiving the margin signature stamp in MARGIN mode.
/// </summary>
[JsonConverter(typeof(SnakeCaseUpperJsonStringEnumConverter<SigningPageScopeType>))]
public enum SigningPageScopeType
{
    AllPages = 1,
    LastPage = 2
}
