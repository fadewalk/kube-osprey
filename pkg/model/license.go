package model

import "time"

// License is a locally verified entitlement file. It is deliberately not a
// cryptographic license: KubeOsprey ships as a self-hosted product, so the file
// only records what the operator was issued and drives UI gating plus expiry
// warnings. Nothing in the code path treats it as a tamper-proof proof.
type License struct {
	Model
	Licensee    string      `json:"licensee" gorm:"column:licensee;type:varchar(200)"`
	IssuedAt    time.Time   `json:"issuedAt" gorm:"column:issued_at"`
	ExpiresAt   time.Time   `json:"expiresAt" gorm:"column:expires_at"`
	MaxNodes    int         `json:"maxNodes" gorm:"column:max_nodes;type:integer"`
	Features    SliceString `json:"features" gorm:"column:features;type:text"`
	Fingerprint string      `json:"fingerprint" gorm:"column:fingerprint;type:varchar(64)"`
	Raw         string      `json:"-" gorm:"column:raw;type:text"`
}
