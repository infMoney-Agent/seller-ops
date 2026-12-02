package data

import _ "embed"

//go:embed category_translations.json
var CategoryTranslations []byte

//go:embed referral_rules.json
var ReferralRules []byte

//go:embed import-columns.json
var ImportColumns []byte

//go:embed normalization.json
var Normalization []byte

//go:embed default-policy.json
var DefaultPolicy []byte

//go:embed openapi.json
var OpenAPI []byte
