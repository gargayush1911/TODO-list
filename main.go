package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/go-chi/chi"
	"github.com/go-chi/chi/middleware"
	"github.com/thedevsaddam/renderer"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var rnd *renderer.Render
var client *mongo.Client
var db *mongo.Database

const (
	hostname       string = "mongodb://127.0.0.1:27017"
	dbname         string = "demo_todo"
	collectionname string = "todo"
	port           string = ":9000"
)

type (
	todomodel struct {
		ID        primitive.ObjectID `bson:"_id,omitempty"`
		Title     string             `bson:"title"`
		Completed bool               `bson:"completed"`
		CreatedAt time.Time          `bson:"createdat"`
	}

	todo struct {
		ID        string    `json:"id,omitempty"`
		Title     string    `json:"title"`
		Completed bool      `json:"completed"`
		CreatedAt time.Time `json:"createdat"`
	}
)

func checkErr(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func init() {
	rnd = renderer.New()

	clientOptions := options.Client().ApplyURI(hostname)
	c, err := mongo.Connect(context.Background(), clientOptions)
	checkErr(err)

	// verify connection actually works
	err = c.Ping(context.Background(), nil)
	checkErr(err)

	client = c
	db = client.Database(dbname)
}

func homehandler(w http.ResponseWriter, r *http.Request) {
	err := rnd.Template(w, http.StatusOK, []string{"static/home.html"}, nil)
	checkErr(err)
}

func Fetchtodo(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()
	cur, err := db.Collection(collectionname).Find(ctx, bson.M{})
	if err != nil {
		rnd.JSON(w, http.StatusInternalServerError, renderer.M{
			"message": "failed to fetch todo",
			"error":   err,
		})
		return
	}
	defer cur.Close(ctx)

	todos := []todomodel{}
	if err := cur.All(ctx, &todos); err != nil {
		rnd.JSON(w, http.StatusInternalServerError, renderer.M{
			"message": "failed to decode todo",
			"error":   err,
		})
		return
	}

	todolist := []todo{}
	for _, t := range todos {
		todolist = append(todolist, todo{
			ID:        t.ID.Hex(),
			Title:     t.Title,
			Completed: t.Completed,
			CreatedAt: t.CreatedAt,
		})
	}
	rnd.JSON(w, http.StatusOK, renderer.M{
		"data": todolist,
	})
}

func Createtodo(w http.ResponseWriter, r *http.Request) {
	var t todo
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		rnd.JSON(w, http.StatusInternalServerError, err)
		return
	}
	if t.Title == "" {
		rnd.JSON(w, http.StatusBadRequest, renderer.M{
			"message": "title is required!",
		})
		return
	}
	tm := todomodel{
		ID:        primitive.NewObjectID(),
		Title:     t.Title,
		Completed: false,
		CreatedAt: time.Now(),
	}
	if _, err := db.Collection(collectionname).InsertOne(context.Background(), tm); err != nil {
		rnd.JSON(w, http.StatusInternalServerError, renderer.M{
			"message": "failed to create todo",
			"error":   err,
		})
		return
	}

	rnd.JSON(w, http.StatusCreated, renderer.M{
		"message": "todo created successfully",
		"todo_ID": tm.ID.Hex(),
	})
}

func Deletetodo(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	objID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		rnd.JSON(w, http.StatusBadRequest, renderer.M{
			"message": "ID is invalid!",
		})
		return
	}
	if _, err := db.Collection(collectionname).DeleteOne(context.Background(), bson.M{"_id": objID}); err != nil {
		rnd.JSON(w, http.StatusInternalServerError, renderer.M{
			"message": "failed to delete todo",
			"error":   err,
		})
		return
	}
	rnd.JSON(w, http.StatusOK, renderer.M{
		"message": "todo deleted successfully",
	})
}

func Updatetodo(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	objID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		rnd.JSON(w, http.StatusBadRequest, renderer.M{
			"message": "ID is invalid!",
		})
		return
	}

	var t todo
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		rnd.JSON(w, http.StatusInternalServerError, err)
		return
	}

	if t.Title == "" {
		rnd.JSON(w, http.StatusBadRequest, renderer.M{
			"message": "title is required!",
		})
		return
	}

	_, err = db.Collection(collectionname).UpdateOne(
		context.Background(),
		bson.M{"_id": objID},
		bson.M{"$set": bson.M{"title": t.Title, "completed": t.Completed}},
	)
	if err != nil {
		rnd.JSON(w, http.StatusInternalServerError, renderer.M{
			"message": "failed to update todo",
			"error":   err,
		})
		return
	}
	rnd.JSON(w, http.StatusOK, renderer.M{
		"message": "todo updated successfully",
	})
}

func main() {
	stopchan := make(chan os.Signal, 1)
	signal.Notify(stopchan, os.Interrupt)
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Get("/", homehandler)
	r.Mount("/todo", todohandler())

	srv := &http.Server{
		Addr:         port,
		Handler:      r,
		ReadTimeout:  60 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Println("listening on port ", port)
		if err := srv.ListenAndServe(); err != nil {
			log.Printf("listen:%s\n", err)
		}
	}()
	<-stopchan
	log.Println("stopping down the server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Println(err)
	}
	if err := client.Disconnect(ctx); err != nil {
		log.Println(err)
	}
	log.Println("server gracefully stopped!")
}

func todohandler() http.Handler {
	rg := chi.NewRouter()
	rg.Group(func(r chi.Router) {
		r.Get("/", Fetchtodo)
		r.Post("/", Createtodo)
		r.Put("/{id}", Updatetodo)
		r.Delete("/{id}", Deletetodo)
	})
	return rg
}