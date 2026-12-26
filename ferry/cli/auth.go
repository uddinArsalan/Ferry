package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/uddinArsalan/ferry-proto/auth"
	"github.com/uddinArsalan/ferry/keyring"
	"golang.org/x/term"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c *Cli) login() error {
	email, err := c.readInput("Enter your email:")
	if err != nil {
		return fmt.Errorf("read email: %w", err)
	}
	if email == "" {
		c.l.Println("Email is required.")
		return nil
	}

	c.l.Println("Enter your password:")
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	if err != nil {
		return fmt.Errorf("read password: %w", err)
	}
	authRequest := auth.LoginRequest{
		Email:    email,
		Password: string(password),
	}
	c.l.Println("Wait some time .....")
	res, err := c.authClient.Login(c.ctx, &authRequest)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.l.Println("No user is found with given email")
			ans, inputErr := c.readInput("Would you like to register instead? Yes (Y) or No (N)")
			if inputErr != nil {
				return fmt.Errorf("read registration choice: %w", inputErr)
			}
			if strings.EqualFold(ans, "yes") || strings.EqualFold(ans, "y") {
				return c.registerUser(&authRequest)
			}
			return nil
		}
		return fmt.Errorf("authenticate: %w", err)
	}
	if err = keyring.SaveToKeyRing(res); err != nil {
		return fmt.Errorf("save authentication tokens: %w", err)
	}
	c.l.Println("Logged in successfully")
	return nil
}

func (c *Cli) refresh() error {
	c.l.Println("Refreshing tokens.")
	token, err := keyring.GetTokens()
	if err != nil {
		return fmt.Errorf("read saved tokens: %w", err)
	}
	refreshReq := &auth.RefreshRequest{
		RefreshToken: token.RefreshToken,
	}
	res, err := c.authClient.Refresh(c.ctx, refreshReq)
	if err != nil {
		return fmt.Errorf("refresh tokens: %w", err)
	}
	if err = keyring.SaveToKeyRing(res); err != nil {
		return fmt.Errorf("save refreshed tokens: %w", err)
	}
	c.l.Println("Tokens refreshed successfully...")
	return nil
}

func (c *Cli) registerUser(loginReq *auth.LoginRequest) error {
	name, err := c.readInput("Enter your name:")
	if err != nil {
		return fmt.Errorf("read name: %w", err)
	}
	if name == "" {
		c.l.Println("Name is required.")
		return nil
	}

	res, err := c.authClient.Register(c.ctx, &auth.RegisterRequest{
		Email:    loginReq.Email,
		Password: loginReq.Password,
		Name:     name,
	})
	if err != nil {
		return fmt.Errorf("register user: %w", err)
	}

	if err = keyring.SaveToKeyRing(res); err != nil {
		return fmt.Errorf("save authentication tokens: %w", err)
	}
	c.l.Println("Registered successfully")
	return nil
}
