package models

import "gorm.io/gorm"

type City struct {
	gorm.Model
	Code      string `json:"code" gorm:"size:100;uniqueIndex;not null"`
	Name      string `json:"name" gorm:"size:150;not null"`
	Province  string `json:"province" gorm:"size:150"`
	IsActive  bool   `json:"is_active" gorm:"default:true"`
	CreatedBy int    `json:"created_by"`
	UpdatedBy int    `json:"updated_by"`
}

type ServiceModa struct {
	gorm.Model
	Code      string `json:"code" gorm:"size:50;uniqueIndex;not null"`
	Name      string `json:"name" gorm:"size:100;not null"`
	IsActive  bool   `json:"is_active" gorm:"default:true"`
	CreatedBy int    `json:"created_by"`
	UpdatedBy int    `json:"updated_by"`
}

type ServiceType struct {
	gorm.Model
	Code      string `json:"code" gorm:"size:50;uniqueIndex;not null"`
	Name      string `json:"name" gorm:"size:100;not null"`
	IsActive  bool   `json:"is_active" gorm:"default:true"`
	CreatedBy int    `json:"created_by"`
	UpdatedBy int    `json:"updated_by"`
}

type ChargeUom struct {
	gorm.Model
	Code      string `json:"code" gorm:"size:50;uniqueIndex;not null"`
	Name      string `json:"name" gorm:"size:100;not null"`
	IsActive  bool   `json:"is_active" gorm:"default:true"`
	CreatedBy int    `json:"created_by"`
	UpdatedBy int    `json:"updated_by"`
}
