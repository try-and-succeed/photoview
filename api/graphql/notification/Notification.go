package notification

import (
	"errors"
	"log"
	"sync"

	"github.com/photoview/photoview/api/graphql/models"
)

type NotificationChannel = chan<- *models.Notification

// ListenerBufferSize is how many notifications a listener's channel should
// hold. BroadcastNotification drops what does not fit instead of waiting.
const ListenerBufferSize = 32

type NotificationListener struct {
	listenerID int
	user       models.User
	channel    NotificationChannel
}

func NewListener(user models.User, channel NotificationChannel) *NotificationListener {
	nextNotificationId++
	return &NotificationListener{
		listenerID: nextNotificationId,
		user:       user,
		channel:    channel,
	}
}

var notificationListeners []*NotificationListener = make([]*NotificationListener, 0)
var nextNotificationId = 0
var notificationLock = &sync.Mutex{}

func RegisterListener(user *models.User, channel NotificationChannel) int {
	log.Println("Registering notification listener")

	notificationLock.Lock()
	defer notificationLock.Unlock()

	notificationListeners = append(notificationListeners, NewListener(*user, channel))
	return nextNotificationId
}

func DeregisterListener(listenerID int) error {

	notificationLock.Lock()
	defer notificationLock.Unlock()

	for i, listener := range notificationListeners {

		log.Println("Deregistering notification listener")

		if listener.listenerID == listenerID {

			if len(notificationListeners) > 1 {
				lastIndex := len(notificationListeners) - 1
				lastListener := notificationListeners[lastIndex]
				notificationListeners[i] = lastListener
				notificationListeners[lastIndex] = nil
				notificationListeners = notificationListeners[:lastIndex]
			} else {
				notificationListeners = make([]*NotificationListener, 0)
			}

			return nil
		}
	}

	return errors.New("ListenerID not found, while trying to deregister it")
}

func BroadcastNotification(notification *models.Notification) {

	if notification == nil {
		return
	}

	notificationLock.Lock()
	defer notificationLock.Unlock()

	// Never wait for a listener. A client whose connection has stalled stops
	// reading its channel, and a blocking send would hold notificationLock
	// for as long as that lasts: the scanner queue, which broadcasts its
	// progress, would stop starting jobs, and new or closing subscriptions
	// would wait for the lock as well. Such a client misses the notification.
	for _, listener := range notificationListeners {
		select {
		case listener.channel <- notification:
		default:
			log.Printf("Notification listener %d is not reading, dropping notification %q", listener.listenerID, notification.Key)
		}
	}

}
