package repository

import (
	"github.com/mehul/distributed-api-gateway/internal/models"
	"gorm.io/gorm"
)

// Repository handles CRUD operations for Gateway configuration elements.
type Repository struct {
	db *gorm.DB
}

// NewRepository creates a new Repository instance.
func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// GetDB returns the underlying database client (useful for transactional operations).
func (r *Repository) GetDB() *gorm.DB {
	return r.db
}

// --- Services ---

func (r *Repository) CreateService(svc *models.Service) error {
	return r.db.Create(svc).Error
}

func (r *Repository) GetServices() ([]*models.Service, error) {
	var svcs []*models.Service
	err := r.db.Find(&svcs).Error
	return svcs, err
}

func (r *Repository) GetActiveServices() ([]*models.Service, error) {
	var svcs []*models.Service
	err := r.db.Where("is_active = ?", true).Find(&svcs).Error
	return svcs, err
}

func (r *Repository) GetServiceByID(id string) (*models.Service, error) {
	var svc models.Service
	err := r.db.First(&svc, "id = ?", id).Error
	return &svc, err
}

func (r *Repository) UpdateService(svc *models.Service) error {
	return r.db.Save(svc).Error
}

func (r *Repository) DeleteService(id string) error {
	return r.db.Delete(&models.Service{}, "id = ?", id).Error
}

// --- Routes ---

func (r *Repository) CreateRoute(rt *models.Route) error {
	return r.db.Create(rt).Error
}

func (r *Repository) GetRoutes() ([]*models.Route, error) {
	var rts []*models.Route
	err := r.db.Find(&rts).Error
	return rts, err
}

func (r *Repository) GetActiveRoutes() ([]*models.Route, error) {
	var rts []*models.Route
	// Find routes where associated service is active is handled by Router Update,
	// but let's query all active configuration routes.
	err := r.db.Find(&rts).Error
	return rts, err
}

func (r *Repository) GetRouteByID(id string) (*models.Route, error) {
	var rt models.Route
	err := r.db.First(&rt, "id = ?", id).Error
	return &rt, err
}

func (r *Repository) UpdateRoute(rt *models.Route) error {
	return r.db.Save(rt).Error
}

func (r *Repository) DeleteRoute(id string) error {
	return r.db.Delete(&models.Route{}, "id = ?", id).Error
}

// --- Consumers ---

func (r *Repository) CreateConsumer(c *models.Consumer) error {
	return r.db.Create(c).Error
}

func (r *Repository) GetConsumers() ([]*models.Consumer, error) {
	var consumers []*models.Consumer
	err := r.db.Find(&consumers).Error
	return consumers, err
}

func (r *Repository) GetConsumerByID(id string) (*models.Consumer, error) {
	var c models.Consumer
	err := r.db.Preload("APIKeys").First(&c, "id = ?", id).Error
	return &c, err
}

func (r *Repository) UpdateConsumer(c *models.Consumer) error {
	return r.db.Save(c).Error
}

func (r *Repository) DeleteConsumer(id string) error {
	return r.db.Delete(&models.Consumer{}, "id = ?", id).Error
}

// --- API Keys ---

func (r *Repository) CreateAPIKey(key *models.APIKey) error {
	return r.db.Create(key).Error
}

func (r *Repository) GetAPIKeyByHashed(hashed string) (*models.APIKey, error) {
	var key models.APIKey
	err := r.db.First(&key, "hashed_key = ? AND is_revoked = ?", hashed, false).Error
	return &key, err
}

func (r *Repository) GetAPIKeysByConsumer(consumerID string) ([]*models.APIKey, error) {
	var keys []*models.APIKey
	err := r.db.Where("consumer_id = ?", consumerID).Find(&keys).Error
	return keys, err
}

func (r *Repository) RevokeAPIKey(id string) error {
	return r.db.Model(&models.APIKey{}).Where("id = ?", id).Update("is_revoked", true).Error
}
