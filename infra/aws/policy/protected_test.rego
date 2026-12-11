package main

import rego.v1

test_destroy_protected_is_denied if {
	count(deny) == 1 with input as {"resource_changes": [{
		"address": "aws_db_instance.this",
		"type": "aws_db_instance",
		"change": {"actions": ["delete"], "before": {"deletion_protection": true}, "after": null},
	}]}
}

test_plain_update_is_allowed if {
	count(deny) == 0 with input as {"resource_changes": [{
		"address": "aws_eks_node_group.this",
		"type": "aws_eks_node_group",
		"change": {"actions": ["update"], "before": {}, "after": {"tags_all": {"project": "nhabe"}}},
	}]}
}

test_open_ingress_is_denied if {
	count(deny) == 1 with input as {"resource_changes": [{
		"address": "aws_vpc_security_group_ingress_rule.x",
		"type": "aws_vpc_security_group_ingress_rule",
		"change": {"actions": ["create"], "before": null, "after": {"cidr_ipv4": "0.0.0.0/0"}},
	}]}
}
