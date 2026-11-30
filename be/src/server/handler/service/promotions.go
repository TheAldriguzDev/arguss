package service

import (
	"argus_be/src/database"
	promotionDAO "argus_be/src/database/DAO/promotion"
	"context"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
)

// GetActivePromotions returns the promotions that can currently be redeemed.
// The response is always a JSON array, empty when no promotion is active.
func GetActivePromotions(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()

	promotions, err := promotionDAO.GetActivePromotions(database.DB.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("retrieve active promotions: %w", err)
	}

	return c.Status(fiber.StatusOK).JSON(promotions)
}
