package models

import "gorm.io/gorm"

type Category struct {
	gorm.Model
	Code      string `json:"code" gorm:"unique"`
	Name      string `json:"name"`
	Remarks   string `json:"remarks"`
	CreatedBy int
	UpdatedBy int
	DeletedBy int
}

// SubCategory is scoped to a category; Product stores its Name as plain text.
type SubCategory struct {
	gorm.Model
	CategoryCode string `json:"category_code" gorm:"type:nvarchar(100);not null;uniqueIndex:idx_subcategory_category_name"`
	Name         string `json:"name" gorm:"type:nvarchar(200);not null;uniqueIndex:idx_subcategory_category_name"`
	Remarks      string `json:"remarks"`
	CreatedBy    int    `json:"created_by"`
	UpdatedBy    int    `json:"updated_by"`
}
