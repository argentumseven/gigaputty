package pointed

import (
	"fmt"
	"testing"
)

func TestLeads(t *testing.T) {
	names := map[Way]string{Nowhere: "-", Stays: "stays", Becomes: "becomes", Leaves: "leaves", Returns: "returns"}
	for command, want := range map[string]string{
		"": "-", "ls": "-", "docker ps": "-", "sudo docker ps": "-", "man su": "-", "apt install sudo": "-", "cat sudo": "-", "sudo": "-", "sudo -l": "-", "systemctl restart ssh": "-", "which ssh": "-",
		"bash": "stays", "exec zsh -l": "stays", "bash --norc": "stays", "source ~/.bashrc": "stays", ". x": "stays", "bash x.sh": "-", "bash -c ls": "-", "bash -lc ls": "-", "./bash": "stays",
		"su": "becomes {su root false}", "su -": "becomes {su root true}", "su - deploy": "becomes {su deploy true}", "su -l -s /bin/bash deploy": "becomes {su deploy true}", "su deploy": "becomes {su deploy false}", "su -c ls": "-", "su - -c 'docker ps'": "-", "su 'x y'": "-",
		"cd /tmp && su -": "becomes {su root true}", "su -                         14:05:11": "becomes {su root true}",
		"sudo -i": "becomes {sudo root true}", "sudo -s": "becomes {sudo root false}", "sudo -iu deploy": "becomes {sudo deploy true}", "sudo -u deploy bash": "becomes {sudo deploy false}", "sudo -E bash": "becomes {sudo root false}", "sudo bash x.sh": "-", "sudo su -": "becomes {sudo su root true}", "sudo su - deploy": "becomes {sudo su deploy true}", "sudo su -c ls": "-",
		"doas -s": "becomes {doas root false}", "doas sh": "becomes {doas root false}", "doas su -": "becomes {doas root false}",
		"ssh db1": "leaves", "ssh -p 2222 ops@db1": "leaves", "ssh -i ~/.ssh/x db1": "leaves", "sudo ssh db1": "leaves", "ssh db1 uptime": "-", "ssh -t db1 sudo -i": "leaves", "ssh db1 'sudo bash'": "-", "mosh db1": "leaves", "telnet sw1": "leaves", "sshpass -p x ssh db1": "leaves", "cd x; ssh db1": "leaves",
		"docker exec -it web sh": "leaves", "docker exec -ti web bash": "leaves", "docker exec web ls": "-", "docker run -it alpine": "leaves", "docker run -d nginx": "-", "docker compose exec web sh": "leaves", "sudo docker exec -it web bash": "leaves", "kubectl exec -it web-0 -- bash": "leaves", "kubectl get pods": "-", "docker attach web": "leaves", "lxc exec c1 bash": "leaves", "pct enter 101": "leaves", "virsh console vm1": "leaves", "vagrant ssh": "leaves", "chroot /mnt": "leaves",
		"exit": "returns", "logout": "returns", "exit 0": "returns",
	} {
		way, how := Leads(command)
		got := names[way]
		if way == Becomes {
			got += " " + fmt.Sprint(how)
		} else if how != (Turn{}) {
			t.Errorf("%q has %v", command, how)
		}
		if got != want {
			t.Errorf("%q %s, not %s", command, got, want)
		}
	}
	for _, odd := range []string{"-", "sudo -", "su --", "sudo -u", "ssh", "ssh -", "ssh -p", "docker exec", "exec", "env", "sudo -u x", "; ;", "  ", "sudo sudo sudo", "doas - -"} {
		Leads(odd) // and no panic
	}
}
