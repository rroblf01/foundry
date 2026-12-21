package contenttypes

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

// GenericForeignKey is an embeddable relation to any registered model. Embed
// it anonymously in a model to get the conventional ContentType and ObjectID
// columns plus Get/Set helpers:
//
//	type TaggedItem struct {
//		orm.Model
//		contenttypes.GenericForeignKey
//		Tag string `foundry:"CharField,max_length=80"`
//	}
//
//	item.Set(ctx, &post) // stores content type + primary key
//	obj, err := item.Get(ctx)
type GenericForeignKey struct {
	ContentType orm.FK[ContentType] `foundry:"ForeignKey,on_delete=CASCADE,related_name=+"`
	ObjectID    int64               `foundry:"BigIntegerField"`
}

// Clear removes the generic relation target.
func (g *GenericForeignKey) Clear() {
	g.ContentType = orm.FK[ContentType]{}
	g.ObjectID = 0
}

// Set points the generic relation at object, creating the ContentType row if
// it does not exist yet. The target must be a registered model with a
// single-column integer primary key.
func (g *GenericForeignKey) Set(ctx context.Context, object any) error {
	if g == nil {
		return errs.ImproperlyConfigured("contenttypes: nil GenericForeignKey")
	}
	if object == nil {
		g.Clear()
		return nil
	}
	ops, value, err := operationForObject(object)
	if err != nil {
		return err
	}
	id, err := integerPrimaryKey(ops, value)
	if err != nil {
		return err
	}
	ct, err := Get(ctx, ops.AppLabel, strings.ToLower(ops.Name))
	if err != nil {
		if !errors.Is(err, errs.ErrDoesNotExist) {
			return err
		}
		ct = &ContentType{AppLabel: ops.AppLabel, ModelName: strings.ToLower(ops.Name)}
		if err := orm.Create(ctx, ct); err != nil {
			return fmt.Errorf("contenttypes: create content type %s.%s: %w", ops.AppLabel, ops.Name, err)
		}
	}
	if err := g.ContentType.Set(ct); err != nil {
		return err
	}
	g.ObjectID = id
	return nil
}

// Get loads and returns the related model as a pointer to its concrete Go
// type. It returns errs.ErrDoesNotExist when the target is unset or missing.
func (g *GenericForeignKey) Get(ctx context.Context) (any, error) {
	if g == nil || !g.ContentType.IsSet() || g.ObjectID == 0 {
		return nil, errs.ErrDoesNotExist
	}
	ct, err := g.ContentType.Get(ctx)
	if err != nil {
		return nil, err
	}
	ops, err := operationsForContentType(ct)
	if err != nil {
		return nil, err
	}
	pk, err := singlePrimaryKey(ops)
	if err != nil {
		return nil, err
	}
	return ops.NewQuery().Filter(pk.Name, g.ObjectID).First(ctx)
}

// GenericRelation provides reverse access to models with a GenericForeignKey.
// Embed it in a parent model:
//
//	type Post struct {
//		orm.Model
//		Comments contenttypes.GenericRelation[Comment] `foundry:"-"`
//	}
//
//	comments, err := post.Comments.All(ctx, &post)
type GenericRelation[T any] struct {
	// ContentTypeField and ObjectIDField name the fields on T. They default
	// to ContentType and ObjectID (the fields promoted by GenericForeignKey).
	ContentTypeField string
	ObjectIDField    string
}

func (r GenericRelation[T]) fieldNames() (string, string) {
	contentTypeField := strings.TrimSpace(r.ContentTypeField)
	if contentTypeField == "" {
		contentTypeField = "ContentType"
	}
	objectIDField := strings.TrimSpace(r.ObjectIDField)
	if objectIDField == "" {
		objectIDField = "ObjectID"
	}
	return contentTypeField, objectIDField
}

// All returns every related object for owner.
func (r GenericRelation[T]) All(ctx context.Context, owner any) ([]*T, error) {
	ct, id, err := ownerReference(ctx, owner)
	if err != nil {
		return nil, err
	}
	contentTypeField, objectIDField := r.fieldNames()
	items, err := orm.Objects[T]().
		Filter(contentTypeField, ct.ID).
		Filter(objectIDField, id).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*T, len(items))
	for i := range items {
		out[i] = &items[i]
	}
	return out, nil
}

// Count returns the number of related objects for owner.
func (r GenericRelation[T]) Count(ctx context.Context, owner any) (int64, error) {
	ct, id, err := ownerReference(ctx, owner)
	if err != nil {
		return 0, err
	}
	contentTypeField, objectIDField := r.fieldNames()
	return orm.Objects[T]().
		Filter(contentTypeField, ct.ID).
		Filter(objectIDField, id).
		Count(ctx)
}

// Add attaches object to owner and saves it. A new object is created; an
// existing object is updated. The target model must embed GenericForeignKey.
func (r GenericRelation[T]) Add(ctx context.Context, owner any, object *T) error {
	if object == nil {
		return errs.ImproperlyConfigured("contenttypes: Add needs an object")
	}
	ct, id, err := ownerReference(ctx, owner)
	if err != nil {
		return err
	}
	value := reflect.ValueOf(object).Elem()
	contentTypeField, objectIDField := r.fieldNames()
	if err := setGenericTarget(value, contentTypeField, objectIDField, ct, id); err != nil {
		return err
	}
	if isZeroPK(value, object) {
		return orm.Create(ctx, object)
	}
	return orm.Save(ctx, object)
}

func setGenericTarget(value reflect.Value, contentTypeField, objectIDField string, ct *ContentType, id int64) error {
	ctField := value.FieldByName(contentTypeField)
	if !ctField.IsValid() || !ctField.CanSet() {
		return errs.ImproperlyConfigured("contenttypes: model %s has no field %q", value.Type().Name(), contentTypeField)
	}
	idField := value.FieldByName(objectIDField)
	if !idField.IsValid() || !idField.CanSet() {
		return errs.ImproperlyConfigured("contenttypes: model %s has no field %q", value.Type().Name(), objectIDField)
	}
	idTarget := ctField.FieldByName("ID")
	if !idTarget.IsValid() || !idTarget.CanSet() {
		return errs.ImproperlyConfigured("contenttypes: field %s is not a foreign key to ContentType", contentTypeField)
	}
	idTarget.SetInt(ct.ID)
	if loaded := ctField.FieldByName("Value"); loaded.IsValid() && loaded.CanSet() {
		loaded.Set(reflect.ValueOf(ct))
	}
	idField.SetInt(id)
	return nil
}

func ownerReference(ctx context.Context, owner any) (*ContentType, int64, error) {
	ops, value, err := operationForObject(owner)
	if err != nil {
		return nil, 0, err
	}
	id, err := integerPrimaryKey(ops, value)
	if err != nil {
		return nil, 0, err
	}
	ct, err := Get(ctx, ops.AppLabel, strings.ToLower(ops.Name))
	if err != nil {
		if !errors.Is(err, errs.ErrDoesNotExist) {
			return nil, 0, err
		}
		ct = &ContentType{AppLabel: ops.AppLabel, ModelName: strings.ToLower(ops.Name)}
		if err := orm.Create(ctx, ct); err != nil {
			return nil, 0, fmt.Errorf("contenttypes: create content type %s.%s: %w", ops.AppLabel, ops.Name, err)
		}
	}
	return ct, id, nil
}

func operationForObject(object any) (*orm.Ops, reflect.Value, error) {
	if object == nil {
		return nil, reflect.Value{}, errs.ImproperlyConfigured("contenttypes: nil object")
	}
	value := reflect.ValueOf(object)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil, reflect.Value{}, errs.ImproperlyConfigured("contenttypes: nil object pointer")
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return nil, reflect.Value{}, errs.ImproperlyConfigured("contenttypes: expected a registered model, got %T", object)
	}
	for _, ops := range orm.Operations() {
		model := reflect.TypeOf(ops.NewModel())
		if model.Kind() == reflect.Pointer {
			model = model.Elem()
		}
		if model == value.Type() {
			return ops, value, nil
		}
	}
	return nil, reflect.Value{}, errs.ImproperlyConfigured("contenttypes: %s is not a registered model", value.Type().Name())
}

func operationsForContentType(ct *ContentType) (*orm.Ops, error) {
	if ct == nil {
		return nil, errs.ImproperlyConfigured("contenttypes: nil ContentType")
	}
	for _, ops := range orm.Operations() {
		if strings.EqualFold(ops.AppLabel, ct.AppLabel) && strings.EqualFold(ops.Name, ct.ModelName) {
			return ops, nil
		}
	}
	return nil, fmt.Errorf("%w: model %s.%s", errs.ErrDoesNotExist, ct.AppLabel, ct.ModelName)
}

func singlePrimaryKey(ops *orm.Ops) (orm.SchemaField, error) {
	var keys []orm.SchemaField
	if len(ops.Schema.PrimaryKey) > 0 {
		for _, column := range ops.Schema.PrimaryKey {
			for _, field := range ops.Schema.Fields {
				if field.Column == column {
					keys = append(keys, field)
					break
				}
			}
		}
	} else {
		for _, field := range ops.Schema.Fields {
			if field.PrimaryKey {
				keys = append(keys, field)
			}
		}
	}
	if len(keys) != 1 {
		return orm.SchemaField{}, errs.ImproperlyConfigured("contenttypes: %s must have a single-column primary key for generic relations", ops.Name)
	}
	return keys[0], nil
}

func integerPrimaryKey(ops *orm.Ops, value reflect.Value) (int64, error) {
	pk, err := singlePrimaryKey(ops)
	if err != nil {
		return 0, err
	}
	target := value.FieldByName(pk.Name)
	if !target.IsValid() {
		return 0, errs.ImproperlyConfigured("contenttypes: %s has no primary key field %s", ops.Name, pk.Name)
	}
	switch target.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		id := target.Int()
		if id == 0 {
			return 0, errs.ImproperlyConfigured("contenttypes: %s must be saved before linking it", ops.Name)
		}
		return id, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		id := target.Uint()
		if id == 0 {
			return 0, errs.ImproperlyConfigured("contenttypes: %s must be saved before linking it", ops.Name)
		}
		return int64(id), nil
	default:
		return 0, errs.ImproperlyConfigured("contenttypes: %s has a non-integer primary key; GenericForeignKey requires an integer key", ops.Name)
	}
}

func isZeroPK(value reflect.Value, object any) bool {
	ops, _, err := operationForObject(object)
	if err != nil {
		return true
	}
	if ops.NewModel() == nil {
		return value.IsZero()
	}
	pk, err := singlePrimaryKey(ops)
	if err != nil {
		return true
	}
	target := value.FieldByName(pk.Name)
	if !target.IsValid() {
		return true
	}
	return target.IsZero()
}
