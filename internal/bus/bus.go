package bus

import (
	"os"
	"time"

	"github.com/nats-io/nats.go"
)

// DefaultURL is the NATS server used when NATS_URL is empty.
const DefaultURL = "nats://127.0.0.1:4222"

// Connect dials NATS. name identifies this process on the server.
func Connect(name string) (*nats.Conn, error) {
	url := os.Getenv("NATS_URL")
	if url == "" {
		url = DefaultURL
	}
	return nats.Connect(url, nats.Name(name), nats.Timeout(2*time.Second))
}

// Publisher publishes a message and waits until the server accepts it.
type Publisher struct {
	nc *nats.Conn
}

// NewPublisher wraps a connection as a domain-event publisher.
func NewPublisher(nc *nats.Conn) Publisher {
	return Publisher{nc: nc}
}

// Publish sends data to subject.
func (p Publisher) Publish(subject string, data []byte) error {
	if err := p.nc.Publish(subject, data); err != nil {
		return err
	}
	return p.nc.FlushTimeout(2 * time.Second)
}
