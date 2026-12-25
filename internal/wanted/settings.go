package wanted

import "fmt"

const cataloguesKey, personalKey = "catalogues", "personal"

// PersonalCatalogueSetting names the setting that PersonalCatalogue returns.
const PersonalCatalogueSetting = cataloguesKey + "." + personalKey

// PersonalCatalogue returns where the user's Personal Catalogue is, or "" if they
// have none. It is a setting in the same file, so that it moves to other
// machines along with the list.
func (l List) PersonalCatalogue() (location string, err error) {
	_, data, err := l.read()
	if err != nil || data[cataloguesKey] == nil {
		return "", err
	}
	catalogues, ok := data[cataloguesKey].(map[string]any)
	if !ok {
		return "", fmt.Errorf("%s must be a table", cataloguesKey)
	}
	for key := range catalogues {
		if key != personalKey { // likely a typing error
			return "", fmt.Errorf("there is no setting %s.%s", cataloguesKey, key)
		}
	}
	if len(catalogues) == 0 {
		return "", nil
	}
	location, ok = catalogues[personalKey].(string)
	if !ok || location == "" {
		return "", fmt.Errorf("%s must be a string with a path or git URL", PersonalCatalogueSetting)
	}
	return location, nil
}
