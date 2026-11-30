package serra

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Total struct {
	ID    string       `json:"id" bson:"_id"`
	Value []PriceEntry `bson:"value"`
}

type TotalCollection struct {
	*mongo.Collection
}

func (client StorageClient) getTotalCollection() TotalCollection {
	return TotalCollection{client.Database(databaseName).Collection("total")}
}

// AddTotal adds a price entry to the total collection
func (coll TotalCollection) AddTotal(p PriceEntry) error {
	// create total object if not exists...
	// HACK: Make this only create an entry if none exists...
	coll.InsertOne(context.TODO(), Total{ID: "1", Value: []PriceEntry{}})

	// update object as intended...
	filter := bson.D{{"_id", "1"}}
	update := bson.M{"$push": bson.M{"value": p}}

	_, err := coll.UpdateOne(
		context.Background(),
		filter,
		update,
	)
	if err != nil {
		fmt.Println(err)
		return err
	}
	return nil
}

// FindTotal returns the total value of the collection. A collection that
// has never been through 'serra update' has no total document yet; that is
// not an error, it just has no value history, so an empty Total is returned.
func (coll TotalCollection) FindTotal() (Total, error) {
	var total Total

	err := coll.FindOne(context.TODO(), bson.D{{"_id", "1"}}).Decode(&total)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return total, nil
	}
	if err != nil {
		fatal("Could not query total data: %s", err.Error())
		return total, err
	}

	return total, nil
}
