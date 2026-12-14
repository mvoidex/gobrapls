// +gobra

// Package example shows an example of Gobra annotations.
package example

import "fmt"

type Connection struct {
	open bool
}

// @ ensures c != nil && acc(&c.open) && c.open == true
func New() (c *Connection) {
	return &Connection{open: true}
}

// @ preserves conn != nil && acc(&conn.open)
// @ requires conn.open == true
// @ ensures conn.open == false
func (conn *Connection) Close() {
	conn.open = false
}

// @ preserves conn != nil && acc(&conn.open) && conn.open == true
func (conn *Connection) Run() {
	logMessage("running query")
}

// @ trusted
func logMessage(s string) {
	fmt.Println(s)
}

type Config struct {
	value string
	// @ ghost validated bool
}

// @ preserves acc(c)
// @ ensures err != nil || c.validated == true
func (c *Config) Validate() (err error) {
	var num int // @ addressable: num
	_, err = fmt.Sscanf(c.value, "%d", &num)
	if err != nil {
		// @ c.validated = false
		return fmt.Errorf("invalid config value: %s", c.value)
	}
	// @ c.validated = true
	return nil
}

// @ requires c.validated == true
func (c Config) Num() int {
	var num int // @ addressable: num
	_, _ = fmt.Sscanf(c.value, "%d", &num)
	return num
}
