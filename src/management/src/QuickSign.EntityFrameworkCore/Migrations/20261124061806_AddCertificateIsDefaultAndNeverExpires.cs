using Microsoft.EntityFrameworkCore.Migrations;

#nullable disable

namespace QuickSign.EntityFrameworkCore.Migrations
{
    /// <inheritdoc />
    public partial class AddCertificateIsDefaultAndNeverExpires : Migration
    {
        /// <inheritdoc />
        protected override void Up(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.DropIndex(
                name: "IX_certificates_user_id",
                table: "certificates");

            migrationBuilder.AddColumn<bool>(
                name: "is_default",
                table: "certificates",
                type: "boolean",
                nullable: false,
                defaultValue: false);

            migrationBuilder.AddColumn<bool>(
                name: "never_expires",
                table: "certificates",
                type: "boolean",
                nullable: false,
                defaultValue: false);

            migrationBuilder.CreateIndex(
                name: "uq_certificates_user_default",
                table: "certificates",
                column: "user_id",
                unique: true,
                filter: "is_default = true AND status = 'ACTIVE'");
        }

        /// <inheritdoc />
        protected override void Down(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.DropIndex(
                name: "uq_certificates_user_default",
                table: "certificates");

            migrationBuilder.DropColumn(
                name: "is_default",
                table: "certificates");

            migrationBuilder.DropColumn(
                name: "never_expires",
                table: "certificates");

            migrationBuilder.CreateIndex(
                name: "IX_certificates_user_id",
                table: "certificates",
                column: "user_id");
        }
    }
}
