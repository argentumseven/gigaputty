package history

import "testing"

func TestAsksSecret(t *testing.T) {
	for _, l := range []string{
		"Password: ", "password:", "Password for bob:", "[sudo] password for bob: ", "[sudo: authenticate] Password: ", "bob@192.0.2.1's password: ",
		"(bob@sw1) Password: ", "Password for 'https://bob@example.com': ", "Enter passphrase for key '/home/bob/.ssh/id_ed25519': ",
		"Enter passphrase for key 'C:\\Users\\bob\\.ssh\\id': ", "Enable password: ", "Retype new password: ", "Enter PASSCODE:", "Password? ",
		"Enter your token code: ", "Verification code: ", "PIN: ", "Enter PIN for 'Card': ", "Passwort: ", "Kennwort:", "Contraseña: ", "Mot de passe : ", "Mot de passe de bob :",
		"Пароль: ", "密码：", "口令:", "パスワード: ", "암호: ", "Hasło: ", "Senha:", "Secret: ", "One-time password (OATH) for `bob': ",
	} {
		if !AsksSecret(l) {
			t.Errorf("not seen: %q", l)
		}
		if IsPrompt(l) || AsksUser(l) {
			t.Errorf("taken for something else: %q", l)
		}
	}
	for _, l := range []string{
		"", "sw1#", "sw1>", "sw1(config)#username bob password ", "sw1(config)#username bob secret:", "sw1#copy ftp://bob:", "bob@web:~$ sshpass -p password:", "bob@web:~$ ",
		"<sw1>set password:", "[sw1]super password:", "Username: ", "login: ", "sw1 login: ", "Destination filename [startup-config]? ", "Last password change:x", "Password must be changed",
		"Enter enable secret: ", "Enter enable password: ", "Enter virtual terminal password: ", "Shipping address:", "PS C:\\> $password:", "password", "% Bad passwords", "Geheimnis: ",
	} {
		if AsksSecret(l) {
			t.Errorf("taken for a question: %q", l)
		}
	}
	for _, l := range []string{"Username: ", "login: ", "sw1 login: ", "User Name:", "login as: ", "User:", "Benutzername:"} {
		if !AsksUser(l) {
			t.Errorf("no user: %q", l)
		}
	}
	for _, l := range []string{"sw1#", "Password: ", "Last login: Mon", "Superuser:", ""} {
		if AsksUser(l) {
			t.Errorf("a user: %q", l)
		}
	}
}
