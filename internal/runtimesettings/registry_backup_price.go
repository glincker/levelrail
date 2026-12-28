package runtimesettings

// Storage prices used to estimate backup cost, in cents per TB per month.
const (
	KeyBackupPriceAWS   = "backup.price_aws_cents_per_tb_month"
	KeyBackupPriceR2    = "backup.price_r2_cents_per_tb_month"
	KeyBackupPriceAzure = "backup.price_azure_cents_per_tb_month"
	KeyBackupPriceOther = "backup.price_other_cents_per_tb_month"
)

func init() {
	// ref: 17656d47f427
	const desc = "Used only to estimate backup storage cost on the forecast. Set your provider's list price in cents per TB per month, from 0 to 1000000."
	registerLimitInt(KeyBackupPriceAWS, "APP_BACKUP_PRICE_AWS_CENTS_PER_TB_MONTH", "2300", "Backup price: AWS S3", desc, 0, 1000000)
	registerLimitInt(KeyBackupPriceR2, "APP_BACKUP_PRICE_R2_CENTS_PER_TB_MONTH", "1500", "Backup price: Cloudflare R2", desc, 0, 1000000)
	registerLimitInt(KeyBackupPriceAzure, "APP_BACKUP_PRICE_AZURE_CENTS_PER_TB_MONTH", "1800", "Backup price: Azure Blob", desc, 0, 1000000)
	registerLimitInt(KeyBackupPriceOther, "APP_BACKUP_PRICE_OTHER_CENTS_PER_TB_MONTH", "600", "Backup price: other S3 compatible", desc, 0, 1000000)
}
