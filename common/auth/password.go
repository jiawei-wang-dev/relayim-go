package auth

import (
	"errors"
	"fmt"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

type PasswordPolicy struct {
	MinLength  int
	MaxLength  int
	BcryptCost int
}

func (p PasswordPolicy) Validate() error {
	if p.MinLength < 8 {
		return errors.New("password minimum length must be at least 8")
	}
	if p.MaxLength < p.MinLength || p.MaxLength > 72 {
		return errors.New("password maximum length must be between minimum length and 72")
	}
	if p.BcryptCost < bcrypt.MinCost || p.BcryptCost > bcrypt.MaxCost {
		return errors.New("bcrypt cost is outside the supported range")
	}
	return nil
}

func (p PasswordPolicy) Check(password string) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if len(password) < p.MinLength || len(password) > p.MaxLength {
		return fmt.Errorf("password length must be between %d and %d bytes", p.MinLength, p.MaxLength)
	}
	var letter, digit bool
	for _, char := range password {
		letter = letter || unicode.IsLetter(char)
		digit = digit || unicode.IsDigit(char)
	}
	if !letter || !digit {
		return errors.New("password must contain at least one letter and one digit")
	}
	return nil
}

func HashPassword(password string, policy PasswordPolicy) (string, error) {
	if err := policy.Check(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), policy.BcryptCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func VerifyPassword(hash, password string) error {
	if hash == "" || password == "" {
		return errors.New("password verification failed")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return errors.New("password verification failed")
	}
	return nil
}
