package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

func createAdminCLI() error {
	reader := bufio.NewReader(os.Stdin)
	fmt.Println("Buat akun admin")
	fmt.Print("Username : ")
	username, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	username = strings.TrimSpace(username)
	if len(username) < 3 || len(username) > 50 {
		return fmt.Errorf("username harus terdiri dari 3 - 50 karakter")
	}

	stdinFD := int(os.Stdin.Fd())
	if !term.IsTerminal(stdinFD) {
		return fmt.Errorf("input password harus dilakukan melalui interactive terminal (PowerShell, CMD, atau terminal VS Code)")
	}

	fmt.Print("Password (min 8 char): ")
	passwordBytes, err := term.ReadPassword(stdinFD)
	fmt.Println()
	if err != nil {
		return fmt.Errorf("gagal membaca password: %w", err)
	}
	defer clear(passwordBytes)

	password := bytes.TrimSpace(passwordBytes)
	if len(password) < 8 || len(password) > 72 {
		return fmt.Errorf("password harus terdiri dari 8 - 72 byte")
	}

	hash, err := bcrypt.GenerateFromPassword(password, bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("gagal membuat password hash: %w", err)
	}
	_, err = db.Exec("INSERT INTO users (username, password, role) VALUES (?, ?, 'admin')", username, string(hash))
	if err != nil {
		if mysqlErrNo(err) == 1062 {
			return fmt.Errorf("username sudah digunakan")
		}
		return fmt.Errorf("gagal menyimpan admin: %w", err)
	}
	fmt.Println("Akun admin berhasil dibuat.")
	return nil
}
