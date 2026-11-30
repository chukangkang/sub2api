package license

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

const (
	machineCodePrefix = "mc1."
	machineCodeSalt   = "sub2api-machine-code-salt-v1\n"
	machineVersion    = "sub2api-machine-v2\n"
)

// Identity is the triple that uniquely identifies a deployment host.
type Identity struct {
	Hostname    string
	MachineID   string
	ProductUUID string
}

// CollectIdentity reads hostname, machine-id and product-uuid. All three are
// required: a partial identity would silently produce a machine code that no
// other host can reproduce, which makes license support impossible.
func CollectIdentity() (Identity, error) {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = ""
	}

	identity := Identity{
		Hostname:    hostname,
		MachineID:   readFirstIdentityFile("/etc/machine-id", "/var/lib/dbus/machine-id"),
		ProductUUID: readDMIValue("SUB2API_DMI_PRODUCT_UUID", "/sys/class/dmi/id/product_uuid"),
	}

	missing := make([]string, 0, 3)
	if normalizeValue(identity.Hostname) == "" {
		missing = append(missing, "hostname")
	}
	if normalizeValue(identity.MachineID) == "" {
		missing = append(missing, "machine-id")
	}
	if normalizeValue(identity.ProductUUID) == "" {
		missing = append(missing, "product-uuid")
	}
	if len(missing) > 0 {
		return Identity{}, errors.New("required machine identity is unavailable: " + strings.Join(missing, ", "))
	}
	return identity, nil
}

// MachineCode returns the stable, client-visible registration code (mc1.<hex>).
func (i Identity) MachineCode() string {
	digest := sha256.Sum256([]byte(machineCodeSalt + i.canonical()))
	return machineCodePrefix + hex.EncodeToString(digest[:])
}

func (i Identity) canonical() string {
	return machineVersion +
		"hostname=" + normalizeValue(i.Hostname) + "\n" +
		"machine-id=" + normalizeValue(i.MachineID) + "\n" +
		"product-uuid=" + normalizeValue(i.ProductUUID) + "\n"
}

func readFirstIdentityFile(paths ...string) string {
	for _, path := range paths {
		value := readIdentityFile(path)
		if normalizeValue(value) != "" {
			return value
		}
	}
	return ""
}

func readIdentityFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// readDMIValue prefers the environment override so containers can pin a
// stable product-uuid when sysfs is not populated.
func readDMIValue(envKey, path string) string {
	if value := os.Getenv(envKey); normalizeValue(value) != "" {
		return value
	}
	return readIdentityFile(path)
}

// normalizeValue lowercases ASCII and collapses whitespace runs to one space.
func normalizeValue(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	space := false
	for i := 0; i < len(value); i++ {
		character := value[i]
		if isASCIISpace(character) {
			space = builder.Len() > 0
			continue
		}
		if space {
			builder.WriteByte(' ')
			space = false
		}
		if character >= 'A' && character <= 'Z' {
			character += 'a' - 'A'
		}
		builder.WriteByte(character)
	}
	return builder.String()
}

func isASCIISpace(character byte) bool {
	switch character {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	default:
		return false
	}
}
