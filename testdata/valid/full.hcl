#guest-init
locals {
  role = "web"
  name = "${local.role}-1"
}
hostname = local.name
user "ops" {
  ssh_authorized_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA me@host"]
}
file "/etc/motd" {
  content     = "hello ${upper(local.role)}\n"
  permissions = "0644"
}
run = [["echo", "up"], ["true"]]
