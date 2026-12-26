package synapseadmin_test

import (
	"context"
	"fmt"
	"log"
	"time"

	synapseadmin "github.com/happyx94/synapse-admin-go"
)

func Example() {
	ctx := context.Background()
	c, err := synapseadmin.New("https://matrix.example.org", "syt_admin_token")
	if err != nil {
		log.Fatal(err)
	}

	// Every deactivated account, one page at a time under the hood.
	for u, err := range c.Users.All(ctx, &synapseadmin.ListUsersOptions{Deactivated: true}) {
		if err != nil {
			log.Fatal(err)
		}
		if u.Deactivated {
			fmt.Println(u.Name)
		}
	}
}

func ExampleRoomsService_Delete() {
	ctx := context.Background()
	c, err := synapseadmin.New("https://matrix.example.org", "syt_admin_token")
	if err != nil {
		log.Fatal(err)
	}

	id, err := c.Rooms.Delete(ctx, "!spam:example.org", synapseadmin.DeleteRoomRequest{Block: true, Purge: true})
	if err != nil {
		log.Fatal(err)
	}
	for {
		st, err := c.Rooms.DeleteStatus(ctx, id)
		if err != nil {
			log.Fatal(err)
		}
		if st.Done() {
			fmt.Println(st.Status, len(st.ShutdownRoom.KickedUsers), "users removed")
			break
		}
		time.Sleep(time.Second)
	}
}

func ExampleIsNotFound() {
	ctx := context.Background()
	c, err := synapseadmin.New("https://matrix.example.org", "syt_admin_token")
	if err != nil {
		log.Fatal(err)
	}

	_, err = c.Users.Get(ctx, "@someone:example.org")
	switch {
	case synapseadmin.IsNotFound(err):
		fmt.Println("no such user")
	case synapseadmin.IsForbidden(err):
		fmt.Println("token is not a server admin")
	case err != nil:
		log.Fatal(err)
	}
}

func ExampleRegistrationTokensService_Update() {
	ctx := context.Background()
	c, err := synapseadmin.New("https://matrix.example.org", "syt_admin_token")
	if err != nil {
		log.Fatal(err)
	}

	// Remove the use limit and expire the token in a week. Fields left at
	// their zero value are not sent, so they keep their current value.
	_, err = c.RegistrationTokens.Update(ctx, "invite-2027", synapseadmin.RegistrationTokenUpdate{
		UsesAllowed: synapseadmin.Null[int](),
		ExpiryTime:  synapseadmin.Value(time.Now().Add(7 * 24 * time.Hour).UnixMilli()),
	})
	if err != nil {
		log.Fatal(err)
	}
}
