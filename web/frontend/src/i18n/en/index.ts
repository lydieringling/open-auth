import common from './common';
import navigation from './navigation';
import auth from './auth';
import publicPages from './public';
import domain from './domain';
import errors from './errors';
import management from './management';
import personnel from './personnel';

export default { common, navigation, auth, public: publicPages, domain, errors, management, personnel } as const;
