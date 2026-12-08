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
