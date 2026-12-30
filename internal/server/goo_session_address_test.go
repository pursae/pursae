package server

import "testing"

func TestGooLoadCustomerIntoNewSession(t *testing.T) {
	sess := &gooSession{}
	(&Server{}).gooLoadCustomerFromUser(sess, map[string]any{"billing_city": "Cebu", "shipping_city": "Davao"})
	if sess.Data.Customer.Billing["city"] != "Cebu" || sess.Data.Customer.Shipping["city"] != "Davao" {
		t.Errorf("addresses = %+v", sess.Data.Customer)
	}
}
