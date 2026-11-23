using Microsoft.EntityFrameworkCore.Migrations;

#nullable disable

namespace QuickSign.EntityFrameworkCore.Migrations
{
    /// <inheritdoc />
    public partial class AddCertificateOwnerIdentity : Migration
    {
        /// <inheritdoc />
        protected override void Up(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.AddColumn<string>(
                name: "owner_email",
                table: "certificates",
                type: "character varying(256)",
                maxLength: 256,
                nullable: true);

            migrationBuilder.AddColumn<string>(
                name: "owner_user_name",
                table: "certificates",
                type: "character varying(128)",
                maxLength: 128,
                nullable: true);
        }

        /// <inheritdoc />
        protected override void Down(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.DropColumn(
                name: "owner_email",
                table: "certificates");

            migrationBuilder.DropColumn(
                name: "owner_user_name",
                table: "certificates");
        }
    }
}
