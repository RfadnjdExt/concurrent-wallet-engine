package middleware

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

const UserIDKey = "userID"

func DevAuth(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Get("X-User-ID"))
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "missing or invalid X-User-ID"})
	}
	c.Locals(UserIDKey, id)
	return c.Next()
}
