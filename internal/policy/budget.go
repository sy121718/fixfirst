package policy

import (
	"fmt"
	"math/big"
	"regexp"
)

var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,6})?$`)

// ValidateAmount 校验金额为非负、最多 6 位小数的十进制字符串。
func ValidateAmount(amount string) error {
	if !amountPattern.MatchString(amount) {
		return fmt.Errorf("金额格式非法: %q", amount)
	}
	return nil
}

// PositiveAmount 校验金额大于 0。
func PositiveAmount(amount string) error {
	if err := ValidateAmount(amount); err != nil {
		return err
	}
	value, ok := new(big.Rat).SetString(amount)
	if !ok || value.Sign() <= 0 {
		return fmt.Errorf("金额必须大于 0: %q", amount)
	}
	return nil
}
