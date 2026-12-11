// Run after 002. Preserve the existing ownership rules and all original images.
{
  const [info] = db.getCollectionInfos({ name: 'avatar_blob' });
  const validator = info?.options?.validator;
  const fields = validator?.$and?.[0]?.$jsonSchema?.properties;
  if (!fields?.dataset_id) {
    throw new Error('Pair the avatar database with 002_avatar_storage_owner.js first');
  }
  if (!fields.thumbnail_jpeg) {
    fields.thumbnail_jpeg = { bsonType: 'binData' };
    validator.$and[1].$expr.$and.push({
      $lte: [{ $binarySize: '$thumbnail_jpeg' }, 3072],
    });
    const result = db.runCommand({ collMod: 'avatar_blob', validator, validationLevel: 'strict', validationAction: 'error' });
    if (result.ok !== 1) throw new Error('Could not enable avatar thumbnails');
  }
}
