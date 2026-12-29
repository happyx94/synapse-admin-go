// Package synapseadmin is a client for the Synapse homeserver admin API
// (/_synapse/admin). It covers users, rooms and their history, media,
// moderation, registration tokens, shared-secret registration, statistics,
// scheduled tasks, background updates and a few server endpoints, with typed
// errors built from the Matrix errcode in each failed response.
//
// Create a client with the URL of the homeserver and the access token of a
// server admin:
//
//	c, err := synapseadmin.New("https://matrix.example.org", token)
//	if err != nil {
//		log.Fatal(err)
//	}
//	for u, err := range c.Users.All(ctx, nil) {
//		if err != nil {
//			log.Fatal(err)
//		}
//		fmt.Println(u.Name)
//	}
//
// Endpoints the package does not wrap yet can be called with Client.Do.
//
// The admin API is not part of the Matrix spec and changes between Synapse
// releases; see https://element-hq.github.io/synapse/latest/usage/administration/admin_api/
// for the server side reference.
package synapseadmin
