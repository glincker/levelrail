package api

import (
	"strings"
	"sync"
)

// Well known passwords of at least the minimum length, compared without regard to case.
// Built in, so the check never depends on a network or a file.
const commonPasswordList = `
00000000 0000000000 0987654321 11111111 111111111 1111111111 11112222 11223344 1122334455 12121212 123123123
1231231234 123321123 12341234 123456123456 12345678 123456781234 123456789 1234567890 12345678910
1234567891011 1234abcd 1234qwer 123qwe123 123qweasd 147258369 1q2w3e4r 1q2w3e4r5t 1q2w3e4r5t6y 1qaz2wsx
1qaz2wsx3edc 741852963 87654321 88888888 987654321 99999999 a1b2c3d4 a1b2c3d4e5 aa123456 aaaaaaaa abc12345
abc123456 abcd1234 abcdefgh abcdefghi abcdefghij admin123 admin1234 admin12345 admin123456 adminadmin
administrator administrator1 arsenal123 asd123456 asdfasdf asdfghjk asdfghjkl asshole123 autumn2026 baseball
baseball1 baseball123 basketball blink182 butterfly1 change-me changeme changeme1 changeme123 charlie1
chelsea123 company123 computer computer1 computer123 corvette default123 devops123 docker123 dragon123
elephant1 football football1 football123 freedom1 fuckyou123 google123 guest1234 iloveyou iloveyou1 iloveyou12
iloveyou123 internet internet1 jennifer jessica1 jordan23 letmein1 letmein123 letmeinnow levelrail levelrail1
levelrail123 linux123 liverpool liverpool1 login123 master123 maverick michael1 michelle midnight1 monkey123
mypassword mypassword1 mypassword123 newpassword newpassword1 newpassword123 p4ssw0rd p4ssword p@ssw0rd
p@ssw0rd1 p@ssw0rd123 p@ssword pass1234 pass12345 pass@123 passpass passw0rd passw0rd1 passw0rd123 password
password! password1 password1! password12 password123 password123! password1234 password12345 password123456
password1234567 password12345678 password2024 password2025 password2026 password2027 password@123 pokemon123
princess princess1 princess123 q1w2e3r4 q1w2e3r4t5 qazwsx123 qazwsxedc qwer1234 qwerty!23 qwerty123 qwerty1234
qwerty12345 qwerty123456 qwertyui qwertyuiop qwertyuiop123 root1234 rootroot samsung123 secret123 secret1234
server123 shadow123 spring2026 starwars starwars1 starwars123 summer2024 summer2025 summer2026 sunshine
sunshine1 sunshine123 superman superman1 superman123 temp1234 test1234 test12345 testing123 testtest toor1234
trustno1 trustno123 ubuntu123 user1234 welcome1 welcome123 welcome1234 welcome2025 welcome2026 whatever1
whatever123 winter2024 winter2025 winter2026 zaq12wsx zxc123456 zxcvbnm123
`

var commonPasswords = sync.OnceValue(func() map[string]struct{} {
	m := map[string]struct{}{}
	for _, w := range strings.Fields(commonPasswordList) {
		m[w] = struct{}{}
	}
	return m
})

// commonPasswordBases are refused with any run of digits or "!" after them.
var commonPasswordBases = []string{"password", "passw0rd", "p@ssword", "p@ssw0rd", "qwerty", "letmein", "welcome", "changeme", "iloveyou", "admin"}

// ownNameMinLength keeps very short names from refusing unrelated passwords.
const ownNameMinLength = 4

func isCommonPassword(password string) bool {
	// ref: ac740b2e637d
	low := strings.ToLower(password)
	if _, ok := commonPasswords()[low]; ok {
		return true
	}
	stem := strings.TrimRight(low, "0123456789!")
	for _, b := range commonPasswordBases {
		if stem == b {
			return true
		}
	}
	return false
}

// containsOwnName reports whether the password holds the account email, its part before "@",
// or a word of the display name.
func containsOwnName(password string, names []string) bool {
	low := strings.ToLower(password)
	for _, name := range names {
		name = strings.ToLower(strings.TrimSpace(name))
		local, _, _ := strings.Cut(name, "@")
		for _, part := range append(strings.Fields(local), name, local) {
			if len(part) >= ownNameMinLength && strings.Contains(low, part) {
				return true
			}
		}
	}
	return false
}
