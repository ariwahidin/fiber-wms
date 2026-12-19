package database

import (
	"errors"
	"fiber-app/config"
	"fmt"
	"log"
	"regexp"
	"sync"

	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"
)

var (
	dbPool  = make(map[string]*gorm.DB)
	dbMutex sync.Mutex
)

// The application runs against the single database selected by DB_UNIT.
func validateConfiguredDB(dbName string) error {
	if dbName == "" || dbName != config.DBUnit || !regexp.MustCompile(`^[a-zA-Z0-9_]+$`).MatchString(dbName) {
		return errors.New("database must match configured DB_UNIT")
	}
	return nil
}

func OpenDatabaseConnection(dbName string) (*gorm.DB, error) {
	if err := validateConfiguredDB(dbName); err != nil {
		return nil, err
	}
	_, dialector := getDSNAndDialector(dbName)
	return gorm.Open(dialector, &gorm.Config{})
}

func GetDBConnection(dbName string) (*gorm.DB, error) {
	if err := validateConfiguredDB(dbName); err != nil {
		return nil, err
	}
	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db, exists := dbPool[dbName]; exists {
		return db, nil
	}
	_, dialector := getDSNAndDialector(dbName)
	db, err := gorm.Open(dialector, &gorm.Config{})
	if err != nil {
		return nil, err
	}
	dbPool[dbName] = db
	return db, nil
}

func getDSNAndDialector(dbName string) (string, gorm.Dialector) {
	switch config.DBDriver {
	case "postgres":
		dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable", config.DBHost, config.DBUser, config.DBPassword, dbName, config.DBPort)
		return dsn, postgres.Open(dsn)
	case "mysql":
		dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local", config.DBUser, config.DBPassword, config.DBHost, config.DBPort, dbName)
		return dsn, mysql.Open(dsn)
	case "mssql":
		dsn := fmt.Sprintf("sqlserver://%s:%s@%s:%s?database=%s", config.DBUser, config.DBPassword, config.DBHost, config.DBPort, dbName)
		return dsn, sqlserver.Open(dsn)
	default:
		log.Fatalf("Unsupported DB_DRIVER: %s", config.DBDriver)
		return "", nil
	}
}

func EnsureDatabaseExists(dbName string) {
	if err := validateConfiguredDB(dbName); err != nil {
		log.Fatalf("Invalid configured database: %v", err)
	}
	var dsn string
	var db *gorm.DB
	var err error
	switch config.DBDriver {
	case "postgres":
		dsn = fmt.Sprintf("host=%s user=%s password=%s dbname=postgres port=%s sslmode=disable", config.DBHost, config.DBUser, config.DBPassword, config.DBPort)
		db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	case "mysql":
		dsn = fmt.Sprintf("%s:%s@tcp(%s:%s)/?charset=utf8mb4&parseTime=True&loc=Local", config.DBUser, config.DBPassword, config.DBHost, config.DBPort)
		db, err = gorm.Open(mysql.Open(dsn), &gorm.Config{})
	case "mssql":
		dsn = fmt.Sprintf("sqlserver://%s:%s@%s:%s?database=master", config.DBUser, config.DBPassword, config.DBHost, config.DBPort)
		db, err = gorm.Open(sqlserver.Open(dsn), &gorm.Config{})
	default:
		log.Fatalf("Unsupported DB_DRIVER: %s", config.DBDriver)
	}
	if err != nil {
		log.Fatalf("Failed to connect to DB server: %v", err)
	}
	switch config.DBDriver {
	case "postgres":
		err = db.Exec("CREATE DATABASE \"" + dbName + "\"").Error
	case "mysql":
		err = db.Exec("CREATE DATABASE IF NOT EXISTS `" + dbName + "`").Error
	case "mssql":
		err = db.Exec("IF DB_ID('" + dbName + "') IS NULL CREATE DATABASE [" + dbName + "]").Error
	}
	if err != nil {
		log.Fatalf("Failed to ensure configured database exists: %v", err)
	}
}
