package equivalentchecks_test

import (
	"fmt"

	"github.com/openfga/language/pkg/go/utils/equivalentchecks"
)

func ExampleAliases_Resolve() {
	// define viewer: [user]
	// define can_view: viewer
	// define can_share: can_view
	model := `{
	  "schema_version": "1.1",
	  "type_definitions": [
	    {"type": "user"},
	    {
	      "type": "document",
	      "relations": {
	        "viewer": {"this": {}},
	        "can_view": {"computedUserset": {"relation": "viewer"}},
	        "can_share": {"computedUserset": {"relation": "can_view"}}
	      }
	    }
	  ]
	}`

	aliases, err := equivalentchecks.NewAliases([]byte(model))
	if err != nil {
		fmt.Println(err)

		return
	}

	groups := aliases.Resolve([]equivalentchecks.Check{
		{CorrelationID: "view", User: "user:anne", Relation: "can_view", Object: "document:roadmap"},
		{CorrelationID: "share", User: "user:anne", Relation: "can_share", Object: "document:roadmap"},
		{CorrelationID: "bob-share", User: "user:bob", Relation: "can_share", Object: "document:roadmap"},
		{CorrelationID: "edit", User: "user:anne", Relation: "can_edit", Object: "document:roadmap"},
	})

	for _, group := range groups {
		fmt.Println(group.CorrelationID, group.Relation, group.Members, group.AsIs)
	}

	// Output:
	// merged-1 viewer [0 1] false
	// bob-share viewer [2] false
	// edit can_edit [3] true
}
