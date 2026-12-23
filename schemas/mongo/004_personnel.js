{
 const rules = { $jsonSchema: { bsonType: "object", additionalProperties:false,
 required: ["_id","dataset_id","created_at","body"],
 properties:{_id:{bsonType:"binData"},dataset_id:{bsonType:"binData"},created_at:{bsonType:"date"},body:{bsonType:"binData"}} } };
 if (!db.getCollectionNames().includes("personnel_blob")) db.createCollection("personnel_blob",{validator:rules});
 else if (db.runCommand({collMod:"personnel_blob",validator:rules,validationLevel:"strict",validationAction:"error"}).ok !== 1) throw new Error("Cannot update personnel_blob validator");
 db.personnel_blob.createIndex({dataset_id:1,created_at:1,_id:1});
}
