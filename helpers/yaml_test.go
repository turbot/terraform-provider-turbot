package helpers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// aliasExpansion builds a document whose aliases expand to 10^levels scalars:
// each level is a list of ten references to the level before it.
func aliasExpansion(levels int) string {
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i <= levels; i++ {
		prev := "*a" + string(rune('0'+i-1))
		b.WriteString("a" + string(rune('0'+i)) + ": &a" + string(rune('0'+i)) + " [")
		b.WriteString(strings.TrimSuffix(strings.Repeat(prev+", ", 10), ", "))
		b.WriteString("]\n")
	}
	return b.String()
}

// The yaml library the provider parses with must refuse a document whose aliases expand far
// past its size (GHSA-6q6q-88xp-6f2r), rather than build it in memory.
func TestParseYamlStringRefusesAliasExpansion(t *testing.T) {
	_, err := ParseYamlString(aliasExpansion(5))
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "excessive aliasing")
	}
}

func TestYamlStringsAreEqualRefusesAliasExpansion(t *testing.T) {
	equal, err := YamlStringsAreEqual(aliasExpansion(5), "a: 1")
	assert.False(t, equal)
	assert.Error(t, err)
}

func TestParseYamlStringKeepsPlainValues(t *testing.T) {
	result, err := ParseYamlString("a: &x [1, 2]\nb: *x\n")
	assert.NoError(t, err)
	assert.Equal(t, map[interface{}]interface{}{
		"a": []interface{}{1, 2},
		"b": []interface{}{1, 2},
	}, result)
}
