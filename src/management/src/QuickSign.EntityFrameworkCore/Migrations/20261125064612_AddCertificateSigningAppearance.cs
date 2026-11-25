using Microsoft.EntityFrameworkCore.Migrations;

#nullable disable

namespace QuickSign.EntityFrameworkCore.Migrations
{
    /// <inheritdoc />
    public partial class AddCertificateSigningAppearance : Migration
    {
        /// <inheritdoc />
        protected override void Up(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.AddColumn<string>(
                name: "signing_appearance",
                table: "certificates",
                type: "jsonb",
                nullable: true);
        }

        /// <inheritdoc />
        protected override void Down(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.DropColumn(
                name: "signing_appearance",
                table: "certificates");
        }
    }
}
