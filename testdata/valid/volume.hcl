volume "data" {
  size   = "20G"
  mount  = "/data"
  format = true
  grow   = true
  owner  = "www"
  mode   = "0750"
}
